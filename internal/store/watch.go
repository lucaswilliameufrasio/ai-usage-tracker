package store

import (
	"database/sql"
	"time"
)

func (s *Store) ConfigureWatch(id, account string, operator bool, minutes int, now time.Time) error {
	result, err := s.db.Exec(`UPDATE devices SET watch_minutes = ?,
		last_contact = CASE WHEN watch_minutes = 0 THEN ? ELSE last_contact END,
		watch_state = CASE WHEN ? = 0 THEN '' ELSE watch_state END,
		watch_late_contact = CASE WHEN ? = 0 THEN 0 ELSE watch_late_contact END
		WHERE id = ? AND revoked_at IS NULL AND (? OR account_id = ?)`, minutes, now.UnixMilli(), minutes, minutes, id, operator, account)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func recordContact(tx *sql.Tx, id string, now time.Time) error {
	_, err := tx.Exec(`UPDATE devices SET last_contact = max(last_contact, ?)
		WHERE id = ? AND watch_minutes > 0 AND revoked_at IS NULL`, now.UnixMilli(), id)
	return err
}

type WatchChange struct {
	ID, Name, State string
	Contact         int64
	Minutes         int
}

func (s *Store) WatchChanges(now time.Time) ([]WatchChange, error) {
	rows, err := s.db.Query(`SELECT id, name, last_contact, watch_minutes,
		CASE WHEN ? - last_contact >= watch_minutes * 60000 THEN 'late' ELSE 'recovered' END AS next_state
		FROM devices WHERE watch_minutes > 0 AND revoked_at IS NULL
		AND ((next_state = 'late' AND watch_state != 'late') OR
		     (next_state = 'recovered' AND watch_state = 'late' AND last_contact > watch_late_contact))`, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []WatchChange
	for rows.Next() {
		var change WatchChange
		if err := rows.Scan(&change.ID, &change.Name, &change.Contact, &change.Minutes, &change.State); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

func (s *Store) MarkWatch(change WatchChange) error {
	baseline := int64(0)
	if change.State == "late" {
		baseline = change.Contact
	}
	_, err := s.db.Exec(`UPDATE devices SET watch_state = ?, watch_late_contact = ?
		WHERE id = ? AND watch_minutes = ? AND last_contact = ? AND revoked_at IS NULL`,
		change.State, baseline, change.ID, change.Minutes, change.Contact)
	return err
}
