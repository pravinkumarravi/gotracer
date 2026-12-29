package pipeline

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"regexp"
	"time"
)

var partitionNameRE = regexp.MustCompile(`^positions_(\d{4})_(\d{2})$`)

// MaintainPartitions pre-creates upcoming monthly positions partitions via ensure_positions_partition
// and optionally drops partitions strictly older than retentionDays (never touching positions_default).
func MaintainPartitions(ctx context.Context, db *sql.DB, monthsAhead, retentionDays int, logger *slog.Logger) error {
	if db == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	if monthsAhead < 1 {
		monthsAhead = 3
	}

	now := time.Now().UTC()
	for i := 0; i <= monthsAhead; i++ {
		target := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, i, 0)
		var name string
		if err := db.QueryRowContext(ctx, `SELECT ensure_positions_partition($1::date)`, target.Format("2006-01-02")).Scan(&name); err != nil {
			return fmt.Errorf("ensure partition %s: %w", target.Format("2006-01"), err)
		}
	}

	if retentionDays <= 0 {
		return nil
	}

	cutoff := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -retentionDays)
	rows, err := db.QueryContext(ctx, `
		SELECT child.relname
		FROM pg_inherits i
		JOIN pg_class parent ON parent.oid = i.inhparent
		JOIN pg_class child ON child.oid = i.inhrelid
		WHERE parent.relname = 'positions'
	`)
	if err != nil {
		return fmt.Errorf("list positions partitions: %w", err)
	}
	defer rows.Close()

	var dropNames []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if name == "positions_default" {
			continue
		}
		matches := partitionNameRE.FindStringSubmatch(name)
		if len(matches) != 3 {
			continue
		}
		partMonth, err := time.Parse("2006-01", matches[1]+"-"+matches[2])
		if err != nil {
			continue
		}
		partEnd := partMonth.UTC().AddDate(0, 1, 0)
		if partEnd.Before(cutoff) {
			dropNames = append(dropNames, name)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, name := range dropNames {
		if !partitionNameRE.MatchString(name) {
			continue
		}
		logger.Info("dropping expired positions partition", "partition", name, "retention_days", retentionDays)
		if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS "`+name+`"`); err != nil {
			return fmt.Errorf("drop partition %s: %w", name, err)
		}
	}
	return nil
}
