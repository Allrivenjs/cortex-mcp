package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// LicenseRow is the persisted licensing state (single row, id=1). Payload is
// the raw License File JSON, empty when no license has ever been applied.
type LicenseRow struct {
	Payload      string
	Status       string
	LockedReason string
	LastCheck    time.Time
}

// GetLicenseState reads the current row, if one exists (found=false in free
// mode / before any license was ever applied).
func (s *Store) GetLicenseState(ctx context.Context) (LicenseRow, bool, error) {
	var r LicenseRow
	var payload, reason *string
	err := s.pool.QueryRow(ctx, `
		SELECT payload, status, locked_reason, last_check FROM license_state WHERE id = 1`,
	).Scan(&payload, &r.Status, &reason, &r.LastCheck)
	if err == pgx.ErrNoRows {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if payload != nil {
		r.Payload = *payload
	}
	if reason != nil {
		r.LockedReason = *reason
	}
	return r, true, nil
}

// SetLicenseState upserts the single license_state row, replacing the
// applied license payload and resetting last_check to now — used when a new
// license is loaded at boot or applied via the admin API.
func (s *Store) SetLicenseState(ctx context.Context, payload, status, reason string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO license_state (id, payload, status, locked_reason, last_check)
		VALUES (1, $1, $2, NULLIF($3,''), now())
		ON CONFLICT (id) DO UPDATE SET
			payload = EXCLUDED.payload, status = EXCLUDED.status,
			locked_reason = EXCLUDED.locked_reason, last_check = now()`,
		payload, status, reason)
	return err
}

// TouchLicenseCheck updates status/reason from a heartbeat tick without
// changing the applied license payload or (when the check succeeded)
// advances last_check — see internal/license.Manager for the grace-period
// semantics that decide when to pass touchTime=true.
func (s *Store) TouchLicenseCheck(ctx context.Context, status, reason string, touchTime bool) error {
	if touchTime {
		_, err := s.pool.Exec(ctx, `
			UPDATE license_state SET status = $1, locked_reason = NULLIF($2,''), last_check = now() WHERE id = 1`,
			status, reason)
		return err
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE license_state SET status = $1, locked_reason = NULLIF($2,'') WHERE id = 1`, status, reason)
	return err
}
