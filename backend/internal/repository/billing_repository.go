package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/google/uuid"
)

// BillingRepository handles database operations for billing
type BillingRepository struct {
	db *sql.DB
}

// NewBillingRepository creates a new billing repository
func NewBillingRepository(db *sql.DB) *BillingRepository {
	return &BillingRepository{db: db}
}

// --- API Keys ---

// SaveAPIKey inserts a new encrypted API key
func (r *BillingRepository) SaveAPIKey(ctx context.Context, key *model.UserAPIKey) error {
	if key.ID == "" {
		key.ID = uuid.New().String()
	}
	key.CreatedAt = time.Now()
	key.UpdatedAt = time.Now()

	query := `
		INSERT INTO user_api_keys (id, owner_id, provider, encrypted_key, key_hint, is_valid, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`
	_, err := r.db.ExecContext(ctx, query,
		key.ID, key.OwnerID, key.Provider, key.EncryptedKey,
		key.KeyHint, key.IsValid, key.CreatedAt, key.UpdatedAt,
	)
	return err
}

// GetAPIKey retrieves a valid API key for an owner and provider
func (r *BillingRepository) GetAPIKey(ctx context.Context, ownerID, provider string) (*model.UserAPIKey, error) {
	query := `
		SELECT id, owner_id, provider, encrypted_key, key_hint, is_valid, created_at, updated_at
		FROM user_api_keys WHERE owner_id = $1 AND provider = $2 AND is_valid = true LIMIT 1
	`
	key := &model.UserAPIKey{}
	err := r.db.QueryRowContext(ctx, query, ownerID, provider).Scan(
		&key.ID, &key.OwnerID, &key.Provider, &key.EncryptedKey,
		&key.KeyHint, &key.IsValid, &key.CreatedAt, &key.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return key, err
}

// GetAPIKeysByOwner lists all API keys for an owner (masked)
func (r *BillingRepository) GetAPIKeysByOwner(ctx context.Context, ownerID string) ([]*model.UserAPIKey, error) {
	query := `
		SELECT id, owner_id, provider, key_hint, is_valid, created_at, updated_at
		FROM user_api_keys WHERE owner_id = $1 ORDER BY created_at DESC
	`
	rows, err := r.db.QueryContext(ctx, query, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []*model.UserAPIKey
	for rows.Next() {
		k := &model.UserAPIKey{}
		if err := rows.Scan(&k.ID, &k.OwnerID, &k.Provider, &k.KeyHint, &k.IsValid, &k.CreatedAt, &k.UpdatedAt); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// DeleteAPIKey deletes an API key
func (r *BillingRepository) DeleteAPIKey(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_api_keys WHERE id = $1`, id)
	return err
}

// --- Model Pricing ---

// ListActiveModels returns all active model pricing entries
func (r *BillingRepository) ListActiveModels(ctx context.Context) ([]*model.ModelPricing, error) {
	query := `
		SELECT id, provider, model_name, display_name, input_per_1m_tokens, output_per_1m_tokens, is_active, updated_at
		FROM model_pricing WHERE is_active = true ORDER BY provider, model_name
	`
	return r.scanModelPricing(ctx, query)
}

// ListAllModels returns all model pricing entries (including inactive)
func (r *BillingRepository) ListAllModels(ctx context.Context) ([]*model.ModelPricing, error) {
	query := `
		SELECT id, provider, model_name, display_name, input_per_1m_tokens, output_per_1m_tokens, is_active, updated_at
		FROM model_pricing ORDER BY provider, model_name
	`
	return r.scanModelPricing(ctx, query)
}

// UpsertModelPricing inserts or updates model pricing
func (r *BillingRepository) UpsertModelPricing(ctx context.Context, p *model.ModelPricing) error {
	if p.ID == "" {
		p.ID = uuid.New().String()
	}
	p.UpdatedAt = time.Now()

	query := `
		INSERT INTO model_pricing (id, provider, model_name, display_name, input_per_1m_tokens, output_per_1m_tokens, is_active, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (provider, model_name) DO UPDATE SET
			display_name = EXCLUDED.display_name,
			input_per_1m_tokens = EXCLUDED.input_per_1m_tokens,
			output_per_1m_tokens = EXCLUDED.output_per_1m_tokens,
			is_active = EXCLUDED.is_active,
			updated_at = EXCLUDED.updated_at
	`
	_, err := r.db.ExecContext(ctx, query,
		p.ID, p.Provider, p.ModelName, p.DisplayName,
		p.InputPer1MTokens, p.OutputPer1MTokens, p.IsActive, p.UpdatedAt,
	)
	return err
}

// UpdateModelPricing updates pricing for a specific model by ID
func (r *BillingRepository) UpdateModelPricing(ctx context.Context, id string, inputPer1M, outputPer1M float64) error {
	query := `UPDATE model_pricing SET input_per_1m_tokens = $2, output_per_1m_tokens = $3, updated_at = $4 WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id, inputPer1M, outputPer1M, time.Now())
	return err
}

// DisableModel sets a model as inactive
func (r *BillingRepository) DisableModel(ctx context.Context, id string) error {
	query := `UPDATE model_pricing SET is_active = false, updated_at = $2 WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id, time.Now())
	return err
}

// GetModelPricing retrieves pricing for a specific provider+model combination
func (r *BillingRepository) GetModelPricing(ctx context.Context, provider, modelName string) (*model.ModelPricing, error) {
	query := `
		SELECT id, provider, model_name, display_name, input_per_1m_tokens, output_per_1m_tokens, is_active, updated_at
		FROM model_pricing WHERE provider = $1 AND model_name = $2 AND is_active = true LIMIT 1
	`
	m := &model.ModelPricing{}
	err := r.db.QueryRowContext(ctx, query, provider, modelName).Scan(
		&m.ID, &m.Provider, &m.ModelName, &m.DisplayName,
		&m.InputPer1MTokens, &m.OutputPer1MTokens, &m.IsActive, &m.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return m, err
}

func (r *BillingRepository) scanModelPricing(ctx context.Context, query string, args ...interface{}) ([]*model.ModelPricing, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []*model.ModelPricing
	for rows.Next() {
		m := &model.ModelPricing{}
		if err := rows.Scan(&m.ID, &m.Provider, &m.ModelName, &m.DisplayName,
			&m.InputPer1MTokens, &m.OutputPer1MTokens, &m.IsActive, &m.UpdatedAt); err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

// --- Usage Records ---

// RecordUsage inserts a usage record
func (r *BillingRepository) RecordUsage(ctx context.Context, record *model.UsageRecord) error {
	if record.ID == "" {
		record.ID = uuid.New().String()
	}
	record.CreatedAt = time.Now()

	query := `
		INSERT INTO usage_records (id, session_id, sandbox_id, owner_id, provider, model, billing_mode, input_tokens, output_tokens, cost, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`
	_, err := r.db.ExecContext(ctx, query,
		record.ID, record.SessionID, record.SandboxID, record.OwnerID,
		record.Provider, record.Model, record.BillingMode,
		record.InputTokens, record.OutputTokens, record.Cost, record.CreatedAt,
	)
	return err
}

// GetUsageSummary returns usage summary for an owner within a time range
func (r *BillingRepository) GetUsageSummary(ctx context.Context, ownerID string, from, to time.Time) (totalCost float64, totalInputTokens, totalOutputTokens int, err error) {
	query := `
		SELECT COALESCE(SUM(cost), 0), COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0)
		FROM usage_records WHERE owner_id = $1 AND created_at >= $2 AND created_at < $3
	`
	err = r.db.QueryRowContext(ctx, query, ownerID, from, to).Scan(&totalCost, &totalInputTokens, &totalOutputTokens)
	return
}

// GetSandboxUsageSummary returns usage summary for a specific sandbox within a time range
func (r *BillingRepository) GetSandboxUsageSummary(ctx context.Context, sandboxID string, from, to time.Time) (totalCost float64, totalInputTokens, totalOutputTokens int, err error) {
	query := `
		SELECT COALESCE(SUM(cost), 0), COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0)
		FROM usage_records WHERE sandbox_id = $1 AND created_at >= $2 AND created_at < $3
	`
	err = r.db.QueryRowContext(ctx, query, sandboxID, from, to).Scan(&totalCost, &totalInputTokens, &totalOutputTokens)
	return
}

// --- Usage Limits ---

// CheckLimit checks if usage limit is exceeded (uses SELECT FOR UPDATE for concurrency safety)
func (r *BillingRepository) CheckLimit(ctx context.Context, ownerID, sandboxID string) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var limit model.UsageLimit
	query := `
		SELECT id, max_cost, max_tokens, current_cost, current_tokens
		FROM usage_limits
		WHERE owner_id = $1 AND (sandbox_id = $2 OR sandbox_id IS NULL)
		AND period_start <= NOW() AND period_end > NOW()
		ORDER BY sandbox_id NULLS LAST LIMIT 1
		FOR UPDATE
	`
	err = tx.QueryRowContext(ctx, query, ownerID, sandboxID).Scan(
		&limit.ID, &limit.MaxCost, &limit.MaxTokens, &limit.CurrentCost, &limit.CurrentTokens,
	)
	if err == sql.ErrNoRows {
		return false, nil // No limit set = unlimited
	}
	if err != nil {
		return false, err
	}

	// Check cost limit
	if limit.MaxCost != nil && limit.CurrentCost >= *limit.MaxCost {
		return true, tx.Commit()
	}
	// Check token limit
	if limit.MaxTokens != nil && limit.CurrentTokens >= *limit.MaxTokens {
		return true, tx.Commit()
	}

	return false, tx.Commit()
}

// IncrementUsage atomically increments the usage counters
func (r *BillingRepository) IncrementUsage(ctx context.Context, ownerID, sandboxID string, cost float64, tokens int) error {
	query := `
		UPDATE usage_limits
		SET current_cost = current_cost + $1, current_tokens = current_tokens + $2, updated_at = NOW()
		WHERE owner_id = $3 AND (sandbox_id = $4 OR sandbox_id IS NULL)
		AND period_start <= NOW() AND period_end > NOW()
	`
	_, err := r.db.ExecContext(ctx, query, cost, tokens, ownerID, sandboxID)
	return err
}

// GetLimits retrieves usage limits for an owner
func (r *BillingRepository) GetLimits(ctx context.Context, ownerID string) ([]*model.UsageLimit, error) {
	query := `
		SELECT id, owner_id, sandbox_id, limit_type, max_cost, max_tokens, current_cost, current_tokens, period_start, period_end, created_at, updated_at
		FROM usage_limits WHERE owner_id = $1 ORDER BY period_start DESC
	`
	rows, err := r.db.QueryContext(ctx, query, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var limits []*model.UsageLimit
	for rows.Next() {
		l := &model.UsageLimit{}
		if err := rows.Scan(&l.ID, &l.OwnerID, &l.SandboxID, &l.LimitType,
			&l.MaxCost, &l.MaxTokens, &l.CurrentCost, &l.CurrentTokens,
			&l.PeriodStart, &l.PeriodEnd, &l.CreatedAt, &l.UpdatedAt); err != nil {
			return nil, err
		}
		limits = append(limits, l)
	}
	return limits, rows.Err()
}

// SetLimit creates or updates a usage limit
func (r *BillingRepository) SetLimit(ctx context.Context, limit *model.UsageLimit) error {
	if limit.ID == "" {
		limit.ID = uuid.New().String()
	}
	limit.CreatedAt = time.Now()
	limit.UpdatedAt = time.Now()

	query := `
		INSERT INTO usage_limits (id, owner_id, sandbox_id, limit_type, max_cost, max_tokens, current_cost, current_tokens, period_start, period_end, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`
	_, err := r.db.ExecContext(ctx, query,
		limit.ID, limit.OwnerID, limit.SandboxID, limit.LimitType,
		limit.MaxCost, limit.MaxTokens, limit.CurrentCost, limit.CurrentTokens,
		limit.PeriodStart, limit.PeriodEnd, limit.CreatedAt, limit.UpdatedAt,
	)
	return err
}
