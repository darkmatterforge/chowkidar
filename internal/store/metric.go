package store

import (
	"context"
	"database/sql"
	"time"

	"chowkidar/internal/rules"
)

// Point is one measurement of an app: memory and processor in percent for a container,
// how many milliseconds the answer took for anything else. Less than zero is not known.
type Point struct {
	At     time.Time
	First  float64
	Second float64
}

const putPoint = `INSERT OR REPLACE INTO metric (host, app, at, first, second) VALUES (?, ?, ?, ?, ?)`

// Measure saves one point for each app.
func (s *Store) Measure(ctx context.Context, points map[rules.App]Point) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for a, p := range points {
			if _, err := tx.ExecContext(ctx, putPoint, a.Host, a.Name, p.At.UnixMilli(), p.First, p.Second); err != nil {
				return err
			}
		}
		return nil
	})
}

// Points returns at most n averaged points of an app since a moment, oldest first.
func (s *Store) Points(ctx context.Context, a rules.App, since, now time.Time, n int) ([]Point, error) {
	step := max(now.Sub(since).Milliseconds()/int64(n), 1)
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT CAST(AVG(at) AS INTEGER), AVG(first), COALESCE(AVG(CASE WHEN second >= 0 THEN second END), -1)
		FROM metric WHERE host = ? AND app = ? AND at >= ? GROUP BY (at - ?) / ? ORDER BY 1`,
		a.Host,
		a.Name,
		since.UnixMilli(),
		since.UnixMilli(),
		step,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Point
	for rows.Next() {
		var p Point
		var at int64
		if err := rows.Scan(&at, &p.First, &p.Second); err != nil {
			return nil, err
		}
		p.At = time.UnixMilli(at)
		out = append(out, p)
	}
	return out, rows.Err()
}
