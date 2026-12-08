// Package store persists profiles, skills, gap analyses and learning paths in
// SQLite, using the pure-Go modernc.org/sqlite driver (no cgo needed).
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/elzaresen/skillpath-go/internal/planner"
)

//go:embed schema.sql
var schema string

// ErrNotFound is returned when a requested row doesn't exist.
var ErrNotFound = errors.New("not found")

// ErrExists is returned when creating something that already exists.
var ErrExists = errors.New("already exists")

const activeProfileKey = "active_profile"

// Store wraps a SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path and applies the schema.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1) // SQLite allows one writer; keep it simple for a CLI.
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// withTx runs fn in a transaction, committing on success.
func (s *Store) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// --- profiles ---

// CreateProfile adds a profile and makes it the active one.
func (s *Store) CreateProfile(ctx context.Context, name string, years float64) (planner.Profile, error) {
	var p planner.Profile
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM profiles WHERE name = ?`, name).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return fmt.Errorf("profile %q: %w", name, ErrExists)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO profiles (name, years_experience) VALUES (?, ?)`, name, years)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		p = planner.Profile{ID: id, Name: name, YearsExperience: years}
		return setSetting(ctx, tx, activeProfileKey, name)
	})
	if err != nil {
		return planner.Profile{}, fmt.Errorf("create profile: %w", err)
	}
	return p, nil
}

// Profile returns a profile by name.
func (s *Store) Profile(ctx context.Context, name string) (planner.Profile, error) {
	var p planner.Profile
	var kind string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, years_experience, goal_kind, goal_text FROM profiles WHERE name = ?`, name,
	).Scan(&p.ID, &p.Name, &p.YearsExperience, &kind, &p.Goal.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("profile %q: %w", name, ErrNotFound)
	}
	p.Goal.Kind = planner.GoalKind(kind)
	return p, err
}

// Profiles lists every profile by name.
func (s *Store) Profiles(ctx context.Context) ([]planner.Profile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, years_experience, goal_kind, goal_text FROM profiles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planner.Profile
	for rows.Next() {
		var p planner.Profile
		var kind string
		if err := rows.Scan(&p.ID, &p.Name, &p.YearsExperience, &kind, &p.Goal.Text); err != nil {
			return nil, err
		}
		p.Goal.Kind = planner.GoalKind(kind)
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdateProfile saves the profile's experience and goal.
func (s *Store) UpdateProfile(ctx context.Context, p planner.Profile) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE profiles SET years_experience = ?, goal_kind = ?, goal_text = ? WHERE id = ?`,
		p.YearsExperience, string(p.Goal.Kind), p.Goal.Text, p.ID)
	return err
}

// ActiveProfile returns the name of the profile commands act on by default.
func (s *Store) ActiveProfile(ctx context.Context) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, activeProfileKey).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("no active profile: %w", ErrNotFound)
	}
	return name, err
}

// UseProfile makes an existing profile the active one.
func (s *Store) UseProfile(ctx context.Context, name string) error {
	if _, err := s.Profile(ctx, name); err != nil {
		return err
	}
	return setSetting(ctx, s.db, activeProfileKey, name)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func setSetting(ctx context.Context, db execer, key, value string) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// --- skills ---

// SetSkill inserts or updates a skill the learner has.
func (s *Store) SetSkill(ctx context.Context, profileID int64, sk planner.SkillLevel) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO profile_skills (profile_id, skill_id, level, years) VALUES (?, ?, ?, ?)
		ON CONFLICT(profile_id, skill_id) DO UPDATE SET level = excluded.level, years = excluded.years`,
		profileID, sk.SkillID, sk.Level, sk.Years)
	return err
}

// RemoveSkill deletes a skill from the learner's profile.
func (s *Store) RemoveSkill(ctx context.Context, profileID int64, skillID int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profile_skills WHERE profile_id = ? AND skill_id = ?`, profileID, skillID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Skills lists the learner's skills.
func (s *Store) Skills(ctx context.Context, profileID int64) ([]planner.SkillLevel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT skill_id, level, years FROM profile_skills WHERE profile_id = ? ORDER BY level DESC, skill_id`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planner.SkillLevel
	for rows.Next() {
		var sk planner.SkillLevel
		if err := rows.Scan(&sk.SkillID, &sk.Level, &sk.Years); err != nil {
			return nil, err
		}
		out = append(out, sk)
	}
	return out, rows.Err()
}

// --- targets and overrides ---

// ReplaceTargets stores the result of a gap analysis.
func (s *Store) ReplaceTargets(ctx context.Context, profileID int64, targets []planner.Target) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM targets WHERE profile_id = ?`, profileID); err != nil {
			return err
		}
		for _, t := range targets {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO targets (profile_id, skill_id, level, reason, source) VALUES (?, ?, ?, ?, ?)`,
				profileID, t.SkillID, t.Level, t.Reason, string(t.Source)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Targets returns the stored gap-analysis result.
func (s *Store) Targets(ctx context.Context, profileID int64) ([]planner.Target, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT skill_id, level, reason, source FROM targets WHERE profile_id = ?`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planner.Target
	for rows.Next() {
		var t planner.Target
		var src string
		if err := rows.Scan(&t.SkillID, &t.Level, &t.Reason, &src); err != nil {
			return nil, err
		}
		t.Source = planner.Source(src)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetOverride records a manual add/remove for the gap analysis.
func (s *Store) SetOverride(ctx context.Context, profileID int64, o planner.Override) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO overrides (profile_id, skill_id, action, level) VALUES (?, ?, ?, ?)
		ON CONFLICT(profile_id, skill_id) DO UPDATE SET action = excluded.action, level = excluded.level`,
		profileID, o.SkillID, string(o.Action), o.Level)
	return err
}

// ClearOverride removes a manual adjustment.
func (s *Store) ClearOverride(ctx context.Context, profileID int64, skillID int) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM overrides WHERE profile_id = ? AND skill_id = ?`, profileID, skillID)
	return err
}

// Overrides lists manual adjustments.
func (s *Store) Overrides(ctx context.Context, profileID int64) ([]planner.Override, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT skill_id, action, level FROM overrides WHERE profile_id = ?`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planner.Override
	for rows.Next() {
		var o planner.Override
		var action string
		if err := rows.Scan(&o.SkillID, &action, &o.Level); err != nil {
			return nil, err
		}
		o.Action = planner.OverrideAction(action)
		out = append(out, o)
	}
	return out, rows.Err()
}

// --- steps ---

// Steps returns the learning path in order.
func (s *Store) Steps(ctx context.Context, profileID int64) ([]planner.Step, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, position, skill_id, from_level, target_level, title, detail, hours, status, source, done_at
		FROM steps WHERE profile_id = ? ORDER BY position`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planner.Step
	for rows.Next() {
		var st planner.Step
		var status, src string
		var doneAt sql.NullString
		if err := rows.Scan(&st.ID, &st.Position, &st.SkillID, &st.FromLevel, &st.TargetLevel,
			&st.Title, &st.Detail, &st.Hours, &status, &src, &doneAt); err != nil {
			return nil, err
		}
		st.Status, st.Source = planner.StepStatus(status), planner.Source(src)
		if doneAt.Valid {
			st.DoneAt, _ = time.Parse(time.RFC3339, doneAt.String)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// SavePath stores a whole learning path: completed steps keep their rows and
// only get renumbered; every open step is replaced by the given open steps.
func (s *Store) SavePath(ctx context.Context, profileID int64, steps []planner.Step) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM steps WHERE profile_id = ? AND status = 'todo'`, profileID); err != nil {
			return err
		}
		for _, st := range steps {
			if st.Status == planner.StepDone {
				if _, err := tx.ExecContext(ctx, `UPDATE steps SET position = ? WHERE id = ? AND profile_id = ?`,
					st.Position, st.ID, profileID); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO steps (profile_id, position, skill_id, from_level, target_level, title, detail, hours, status, source)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'todo', ?)`,
				profileID, st.Position, st.SkillID, st.FromLevel, st.TargetLevel, st.Title, st.Detail, st.Hours, string(st.Source)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ResetSteps deletes the whole path, including completed steps.
func (s *Store) ResetSteps(ctx context.Context, profileID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM steps WHERE profile_id = ?`, profileID)
	return err
}

// CompleteStep marks a step done and raises the learner's level in that
// skill to the step's target, in one transaction.
func (s *Store) CompleteStep(ctx context.Context, profileID int64, position int, at time.Time) (planner.Step, error) {
	var st planner.Step
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRowContext(ctx,
			`SELECT id, skill_id, target_level, title, status FROM steps WHERE profile_id = ? AND position = ?`,
			profileID, position).Scan(&st.ID, &st.SkillID, &st.TargetLevel, &st.Title, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("step %d: %w", position, ErrNotFound)
		}
		if err != nil {
			return err
		}
		if planner.StepStatus(status) == planner.StepDone {
			return fmt.Errorf("step %d: %w", position, ErrExists)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE steps SET status = 'done', done_at = ? WHERE id = ?`,
			at.UTC().Format(time.RFC3339), st.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO profile_skills (profile_id, skill_id, level) VALUES (?, ?, ?)
			ON CONFLICT(profile_id, skill_id) DO UPDATE SET level = max(level, excluded.level)`,
			profileID, st.SkillID, st.TargetLevel)
		return err
	})
	st.Position, st.Status, st.DoneAt = position, planner.StepDone, at
	return st, err
}
