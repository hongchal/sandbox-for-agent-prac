package repository

import (
	"context"
	"database/sql"

	"github.com/agent-sandbox/platform/internal/model"
)

// SkillRepository manages sandbox_skills records.
type SkillRepository struct {
	db *sql.DB
}

// NewSkillRepository creates a new SkillRepository.
func NewSkillRepository(db *sql.DB) *SkillRepository {
	return &SkillRepository{db: db}
}

// ListBySandbox returns all skills installed in a sandbox.
func (r *SkillRepository) ListBySandbox(ctx context.Context, sandboxID string) ([]model.SandboxSkill, error) {
	query := `SELECT id, sandbox_id, skill_name, status, installed_at
	          FROM sandbox_skills WHERE sandbox_id = $1 ORDER BY installed_at`
	rows, err := r.db.QueryContext(ctx, query, sandboxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var skills []model.SandboxSkill
	for rows.Next() {
		var s model.SandboxSkill
		if err := rows.Scan(&s.ID, &s.SandboxID, &s.SkillName, &s.Status, &s.InstalledAt); err != nil {
			return nil, err
		}
		skills = append(skills, s)
	}
	return skills, rows.Err()
}

// GetByName returns a specific skill installation record.
func (r *SkillRepository) GetByName(ctx context.Context, sandboxID, skillName string) (*model.SandboxSkill, error) {
	query := `SELECT id, sandbox_id, skill_name, status, installed_at
	          FROM sandbox_skills WHERE sandbox_id = $1 AND skill_name = $2`
	var s model.SandboxSkill
	err := r.db.QueryRowContext(ctx, query, sandboxID, skillName).Scan(
		&s.ID, &s.SandboxID, &s.SkillName, &s.Status, &s.InstalledAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &s, err
}

// Create inserts a new skill installation record.
func (r *SkillRepository) Create(ctx context.Context, sandboxID, skillName string, status model.SkillInstallStatus) error {
	query := `INSERT INTO sandbox_skills (sandbox_id, skill_name, status)
	          VALUES ($1, $2, $3)
	          ON CONFLICT (sandbox_id, skill_name) DO UPDATE SET status = $3`
	_, err := r.db.ExecContext(ctx, query, sandboxID, skillName, status)
	return err
}

// UpdateStatus updates the status of a skill installation.
func (r *SkillRepository) UpdateStatus(ctx context.Context, sandboxID, skillName string, status model.SkillInstallStatus) error {
	query := `UPDATE sandbox_skills SET status = $1 WHERE sandbox_id = $2 AND skill_name = $3`
	_, err := r.db.ExecContext(ctx, query, status, sandboxID, skillName)
	return err
}

// Delete removes a skill installation record.
func (r *SkillRepository) Delete(ctx context.Context, sandboxID, skillName string) error {
	query := `DELETE FROM sandbox_skills WHERE sandbox_id = $1 AND skill_name = $2`
	_, err := r.db.ExecContext(ctx, query, sandboxID, skillName)
	return err
}
