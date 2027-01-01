package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/nativelines"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// Symbol hold (monitor-v1 "Grouping"): an error whose source map is missing
// waits this long, if its bundle was first reported within holdNewBundle.
const (
	symbolHold    = 10 * time.Minute
	holdNewBundle = 24 * time.Hour
	// maxLookupBytes bounds a stored lookup the worker loads.
	maxLookupBytes = 256 << 20
	// lookupCacheSize is how many parsed lookups stay in memory.
	lookupCacheSize = 8
)

// Lookups loads parsed symbol files from the monitoring bucket and keeps the
// most recently used few in memory.
type Lookups struct {
	store *objstore.Store
	mu    sync.Mutex
	order []string
	byKey map[string]any
}

// NewLookups reads from store, opened with the monitoring bucket's credential.
func NewLookups(store *objstore.Store) *Lookups {
	return &Lookups{store: store, byKey: map[string]any{}}
}

// get is a symbol file's parsed lookup: a *monitor.SourceLookup, a
// *monitor.R8Map, a nativelines.Table or a monitor.DartMap, by kind.
func (l *Lookups) get(ctx context.Context, org, app uuid.UUID, kind, debugID string) (any, error) {
	key := monitor.LookupKey(org, app, kind, debugID)
	l.mu.Lock()
	if v, ok := l.byKey[key]; ok {
		l.mu.Unlock()
		return v, nil
	}
	l.mu.Unlock()
	data, err := l.store.ReadMonitor(ctx, key, maxLookupBytes)
	if err != nil {
		return nil, err
	}
	var v any
	switch kind {
	case monitor.SymbolR8:
		v, err = monitor.DecodeR8(data)
	case monitor.SymbolNative:
		v, err = nativelines.Decode(data)
	case monitor.SymbolDartMap:
		v, err = monitor.DecodeDartMap(data)
	default:
		v, err = monitor.DecodeLookup(data)
	}
	if err != nil {
		return nil, fmt.Errorf("lookup %s: %w", key, err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.byKey[key]; !ok {
		l.order = append(l.order, key)
		if len(l.order) > lookupCacheSize {
			delete(l.byKey, l.order[0])
			l.order = l.order[1:]
		}
	}
	l.byKey[key] = v
	return v, nil
}

var bundleFile = []string{".bundle", ".jsbundle", ".hbc"}

func inBundle(f monitor.Frame) bool {
	for _, s := range bundleFile {
		if strings.HasSuffix(f.File, s) {
			return true
		}
	}
	return false
}

// symbolicate rewrites an error's bundle frames from its bundle's source map
// and notes the outcome on the error. hold says the error should wait for its
// map instead (the caller leaves it in the inbox until the time given).
func symbolicate(ctx context.Context, q *workerstore.Queries, l *Lookups, org uuid.UUID, r workerstore.ClaimInboxRow, e *monitor.Error, bundle string) (hold time.Time, err error) {
	needs := false
	for _, x := range e.Exceptions {
		for _, f := range x.Frames {
			needs = needs || (x.Language == "javascript" && inBundle(f))
		}
	}
	if !needs || l == nil {
		return time.Time{}, nil
	}
	if bundle == "" {
		e.Symbolication = &monitor.Symbolication{Status: "no_digest"}
		return time.Time{}, nil
	}
	_, err = q.ReadySymbolFile(ctx, workerstore.ReadySymbolFileParams{OrgID: org, AppID: r.AppID, Kind: monitor.SymbolJS, DebugID: bundle})
	if errors.Is(err, pgx.ErrNoRows) {
		first, err := q.BundleFirstSeen(ctx, workerstore.BundleFirstSeenParams{OrgID: org, AppID: r.AppID, BundleDigest: pgtype.Text{String: bundle, Valid: true}})
		if err != nil {
			return time.Time{}, err
		}
		until := r.ReceivedAt.Time.Add(symbolHold)
		if time.Now().Before(until) && (!first.Valid || time.Since(first.Time) < holdNewBundle) {
			return until, nil
		}
		e.Symbolication = &monitor.Symbolication{Status: "missing", BundleSHA256: bundle}
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	v, err := l.get(ctx, org, r.AppID, monitor.SymbolJS, bundle)
	if err != nil {
		return time.Time{}, err
	}
	lookup := v.(*monitor.SourceLookup)
	for i := range e.Exceptions {
		x := &e.Exceptions[i]
		if x.Language != "javascript" {
			continue
		}
		for j := range x.Frames {
			f := &x.Frames[j]
			if !inBundle(*f) {
				continue
			}
			m, ok := lookup.Find(int(f.Line), int(f.Column))
			if !ok {
				continue
			}
			if m.Name != "" {
				f.Function = m.Name
			}
			f.File, f.Line, f.Column, f.InApp, f.Context = m.Source, int64(m.Line), int64(m.Column), !strings.Contains(m.Source, "node_modules/"), m.Context
		}
	}
	e.Symbolication = &monitor.Symbolication{Status: "ok", BundleSHA256: bundle}
	return time.Time{}, nil
}

type symbolWorker struct {
	river.WorkerDefaults[monitor.SymbolArgs]
	pool    *pgxpool.Pool
	staging *objstore.Store
	monitor *objstore.Store
}

func (w *symbolWorker) Work(ctx context.Context, job *river.Job[monitor.SymbolArgs]) error {
	return ProcessSymbolFile(ctx, w.pool, w.staging, w.monitor, job.Args.OrgID, job.Args.ID)
}

// ProcessSymbolFile parses an uploaded symbol file into its lookup (ADR-0036
// §19): length and SHA-256 must match what the CLI declared, the file must
// parse within the limits (a line table must also name its debug ID), and
// the lookup goes to the monitoring bucket. A
// failure the uploader can fix rejects the file with a reason; storage
// failures are retried.
func ProcessSymbolFile(ctx context.Context, pool *pgxpool.Pool, staging, mon *objstore.Store, org, id uuid.UUID) error {
	var f workerstore.SymbolFileToProcessRow
	err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
		var err error
		f, err = q.SymbolFileToProcess(ctx, workerstore.SymbolFileToProcessParams{OrgID: org, ID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	key := monitor.SymbolStagingKey(org, f.AppID, id)
	var buf bytes.Buffer
	n, err := staging.ReadStaged(ctx, key, &buf, f.SizeBytes)
	reason := ""
	switch {
	case errors.Is(err, objstore.ErrNotFound):
		reason = "nothing was uploaded; start a new upload"
	case err != nil:
		return err
	case n != f.SizeBytes:
		reason = fmt.Sprintf("the upload is %d bytes, not the %d declared", n, f.SizeBytes)
	default:
		sum := sha256.Sum256(buf.Bytes())
		if hex.EncodeToString(sum[:]) != f.MapSha256 {
			reason = "the upload's SHA-256 isn't the declared mapSha256"
		}
	}
	if reason == "" {
		data, why, err := parseSymbolFile(f.Kind, f.DebugID, buf.Bytes())
		switch {
		case err != nil:
			return err
		case why != "":
			reason = why
		default:
			if err := mon.PutMonitor(ctx, monitor.LookupKey(org, f.AppID, f.Kind, f.DebugID), data); err != nil {
				return err
			}
		}
	}
	status, why := "ready", pgtype.Text{}
	if reason != "" {
		status, why = "rejected", pgtype.Text{String: reason, Valid: true}
	}
	if err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
		return q.FinishSymbolFile(ctx, workerstore.FinishSymbolFileParams{OrgID: org, ID: id, Status: status, RejectReason: why})
	}); err != nil {
		return err
	}
	return staging.DeleteStaged(ctx, key)
}

// parseSymbolFile turns an uploaded file of kind into the lookup the
// monitoring bucket keeps, or says why the file is refused.
func parseSymbolFile(kind, debugID string, raw []byte) (data []byte, reason string, err error) {
	switch kind {
	case monitor.SymbolR8:
		m, perr := monitor.ParseR8(raw)
		if perr != nil {
			return nil, strings.TrimPrefix(perr.Error(), "R8 mapping: "), nil
		}
		data, err = m.Encode()
		return data, "", err
	case monitor.SymbolNative:
		t, perr := nativelines.Decode(raw)
		switch {
		case perr != nil:
			return nil, "not a line table: " + perr.Error(), nil
		case t.BuildID != debugID:
			return nil, "the line table is for build ID " + t.BuildID + ", not " + debugID, nil
		}
		return raw, "", nil
	case monitor.SymbolDartMap:
		m, perr := monitor.ParseDartMap(raw)
		if perr != nil {
			return nil, "not a Flutter obfuscation map: " + perr.Error(), nil
		}
		data, err = m.Encode()
		return data, "", err
	default:
		lookup, perr := monitor.ParseSourceMap(raw)
		if perr != nil {
			return nil, strings.TrimPrefix(perr.Error(), "source map: "), nil
		}
		data, err = lookup.Encode()
		return data, "", err
	}
}

// purgeSymbolFiles deletes the staged uploads and stored lookups of an
// organization's source maps, or one app's when app is set, before their
// rows are purged. Missing files are fine.
func purgeSymbolFiles(ctx context.Context, pool *pgxpool.Pool, staging, mon *objstore.Store, org uuid.UUID, app uuid.NullUUID) error {
	var rows []workerstore.SymbolKeysRow
	if err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
		var err error
		rows, err = q.SymbolKeys(ctx, workerstore.SymbolKeysParams{OrgID: org, AppID: app})
		return err
	}); err != nil {
		return fmt.Errorf("symbol keys: %w", err)
	}
	for _, r := range rows {
		if err := errors.Join(staging.DeleteStaged(ctx, monitor.SymbolStagingKey(org, r.AppID, r.ID)),
			mon.DeleteMonitor(ctx, monitor.LookupKey(org, r.AppID, r.Kind, r.DebugID))); err != nil {
			return err
		}
	}
	return nil
}
