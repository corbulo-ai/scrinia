// Package store keeps orders in a database and their files on disk.
package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
)

// Orders are the orders of the shop.
type Orders struct{ db *sql.DB }

// New returns the orders kept in db.
func New(db *sql.DB) *Orders { return &Orders{db: db} }

// Status reads the status of an order.
func (o *Orders) Status(ctx context.Context, id string) (status string, err error) {
	err = o.db.QueryRowContext(ctx, "SELECT status FROM orders WHERE id = $1", id).Scan(&status)
	return status, err
}

// Cancel marks an order as cancelled.
func (o *Orders) Cancel(ctx context.Context, id string) error {
	_, err := o.db.ExecContext(ctx, "UPDATE orders SET status = 'cancelled' WHERE id = $1", id)
	return err
}

// Remove deletes a file of the shop.
func Remove(dir, name string) error {
	return os.RemoveAll(filepath.Join(dir, name))
}
