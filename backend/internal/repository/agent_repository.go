package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/google/uuid"
)

// AgentRepository handles database operations for agents
type AgentRepository struct {
	db *sql.DB
}

// NewAgentRepository creates a new agent repository
func NewAgentRepository(db *sql.DB) *AgentRepository {
	return &AgentRepository{db: db}
}

// Create inserts a new agent into the database
func (r *AgentRepository) Create(ctx context.Context, agent *model.Agent) error {
	if agent.ID == "" {
		agent.ID = uuid.New().String()
	}
	agent.CreatedAt = time.Now()
	agent.UpdatedAt = time.Now()

	specJSON, err := json.Marshal(agent.Spec)
	if err != nil {
		specJSON = []byte("{}")
	}

	query := `
		INSERT INTO agents (id, name, description, version, status, owner_id, spec, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			version = EXCLUDED.version,
			spec = EXCLUDED.spec,
			updated_at = EXCLUDED.updated_at
	`
	_, err = r.db.ExecContext(ctx, query,
		agent.ID, agent.Name, agent.Description, agent.Version,
		agent.Status, agent.OwnerID, specJSON,
		agent.CreatedAt, agent.UpdatedAt,
	)
	return err
}

// GetByID retrieves an agent by its ID
func (r *AgentRepository) GetByID(ctx context.Context, id string) (*model.Agent, error) {
	query := `
		SELECT id, name, description, version, status, owner_id, spec, created_at, updated_at
		FROM agents WHERE id = $1
	`
	agent := &model.Agent{}
	var specJSON []byte
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&agent.ID, &agent.Name, &agent.Description, &agent.Version,
		&agent.Status, &agent.OwnerID, &specJSON,
		&agent.CreatedAt, &agent.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(specJSON) > 0 {
		json.Unmarshal(specJSON, &agent.Spec)
	}
	return agent, nil
}

// List retrieves all agents (system templates + optionally user-created)
func (r *AgentRepository) List(ctx context.Context, ownerID *string) ([]*model.Agent, error) {
	var query string
	var args []interface{}

	if ownerID != nil {
		// Return system templates + user's own agents
		query = `
			SELECT id, name, description, version, status, owner_id, spec, created_at, updated_at
			FROM agents WHERE owner_id IS NULL OR owner_id = $1
			ORDER BY owner_id NULLS FIRST, name ASC
		`
		args = append(args, *ownerID)
	} else {
		// Return all agents
		query = `
			SELECT id, name, description, version, status, owner_id, spec, created_at, updated_at
			FROM agents ORDER BY owner_id NULLS FIRST, name ASC
		`
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var agents []*model.Agent
	for rows.Next() {
		agent := &model.Agent{}
		var specJSON []byte
		if err := rows.Scan(
			&agent.ID, &agent.Name, &agent.Description, &agent.Version,
			&agent.Status, &agent.OwnerID, &specJSON,
			&agent.CreatedAt, &agent.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if len(specJSON) > 0 {
			json.Unmarshal(specJSON, &agent.Spec)
		}
		agents = append(agents, agent)
	}
	return agents, rows.Err()
}

// Update updates an existing agent
func (r *AgentRepository) Update(ctx context.Context, agent *model.Agent) error {
	agent.UpdatedAt = time.Now()
	specJSON, err := json.Marshal(agent.Spec)
	if err != nil {
		specJSON = []byte("{}")
	}

	query := `
		UPDATE agents SET name = $2, description = $3, version = $4, status = $5, spec = $6, updated_at = $7
		WHERE id = $1
	`
	_, err = r.db.ExecContext(ctx, query,
		agent.ID, agent.Name, agent.Description, agent.Version,
		agent.Status, specJSON, agent.UpdatedAt,
	)
	return err
}

// Delete removes an agent from the database
func (r *AgentRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM agents WHERE id = $1`, id)
	return err
}
