package tenantstore

import "github.com/jackc/pgx/v5"

// Tx returns the transaction q runs in, so a job can be inserted atomically
// with q's writes (River InsertTx). ok is false when q is not in a transaction.
func (q *Queries) Tx() (tx pgx.Tx, ok bool) {
	tx, ok = q.db.(pgx.Tx)
	return tx, ok
}
