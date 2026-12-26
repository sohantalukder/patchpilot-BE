package tenancy

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/dataschema"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// DataSchema is one immutable major version of a named data schema (ADR-0028 §1).
type DataSchema struct {
	ID        uuid.UUID
	Name      string
	Major     int
	Keys      []dataschema.Key
	CreatedBy string
	CreatedAt time.Time
}

var (
	needDataRead  = need{perm: authz.DataRead, scope: ScopeDataRead}
	needDataWrite = need{perm: authz.DataWrite, scope: ScopeDataWrite}
)

// CreateDataSchema stores a new schema major. A name and major exist once;
// changing keys means a new major.
func (s *Service) CreateDataSchema(ctx context.Context, a Actor, orgID, appID uuid.UUID, name string, major int, keysJSON []byte) (DataSchema, error) {
	ref := signing.SchemaRef{Name: name, Major: major}
	if !ref.Valid() {
		return DataSchema{}, fmt.Errorf("%w: a schema name is 1 to 39 of a-z, 0-9 and -, starting with a letter or digit, and its major is 1 to %d", ErrInvalidArgument, signing.MaxSchemaMajor)
	}
	keys, err := dataschema.ParseKeys(keysJSON)
	if err != nil {
		return DataSchema{}, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	stored, err := json.Marshal(keys)
	if err != nil {
		return DataSchema{}, err
	}
	var out DataSchema
	err = s.as(ctx, a, orgID, needDataWrite, "data.schema.create", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.InsertDataSchema(ctx, tenantstore.InsertDataSchemaParams{
			OrgID: orgID, AppID: appID, Name: ref.Name, Major: int32(ref.Major), Keys: stored,
			CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
		})
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %s@%d already exists; schemas never change, create a new major", ErrConflict, name, major)
		}
		if err != nil {
			return fmt.Errorf("insert data schema: %w", err)
		}
		out, err = schemaOf(row)
		if err != nil {
			return err
		}
		return audit(ctx, q, m, "data.schema.create", "success", "data_schema", row.ID)
	})
	return out, err
}

// ListDataSchemas lists one page of an app's schemas by name, newest major
// first, and the token for the next page ("" at the end).
func (s *Service) ListDataSchemas(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]DataSchema, string, error) {
	ak, aid, err := paging.TextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []DataSchema
	var next string
	err = s.as(ctx, a, orgID, needDataRead, "data.schema.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListDataSchemas(ctx, tenantstore.ListDataSchemasParams{OrgID: orgID, AppID: appID, AfterKey: ak, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list data schemas: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListDataSchemasRow) string { return paging.TextToken(r.SortKey, r.DataSchema.ID) })
		for _, r := range rows {
			sc, err := schemaOf(r.DataSchema)
			if err != nil {
				return err
			}
			out = append(out, sc)
		}
		return nil
	})
	return out, next, err
}

// GetDataSchema returns one schema major.
func (s *Service) GetDataSchema(ctx context.Context, a Actor, orgID, appID uuid.UUID, name string, major int) (DataSchema, error) {
	var out DataSchema
	err := s.as(ctx, a, orgID, needDataRead, "data.schema.get", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = loadSchema(ctx, q, orgID, appID, name, major)
		return err
	})
	return out, err
}

func loadSchema(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, name string, major int) (DataSchema, error) {
	row, err := q.GetDataSchemaByName(ctx, tenantstore.GetDataSchemaByNameParams{OrgID: orgID, AppID: appID, Name: name, Major: int32(major)})
	if errors.Is(err, pgx.ErrNoRows) {
		return DataSchema{}, ErrNotFound
	}
	if err != nil {
		return DataSchema{}, fmt.Errorf("get data schema: %w", err)
	}
	return schemaOf(row)
}

func schemaOf(r tenantstore.DataSchema) (DataSchema, error) {
	keys, err := dataschema.ParseKeys(r.Keys)
	if err != nil {
		return DataSchema{}, fmt.Errorf("stored schema %s@%d: %w", r.Name, r.Major, err)
	}
	return DataSchema{ID: r.ID, Name: r.Name, Major: int(r.Major), Keys: keys, CreatedBy: r.CreatedByType, CreatedAt: r.CreatedAt.Time}, nil
}

// KeysJSON is the schema's key definitions as a JSON array.
func (s DataSchema) KeysJSON() ([]byte, error) {
	if s.Keys == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(s.Keys)
}
