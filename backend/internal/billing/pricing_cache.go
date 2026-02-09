package billing

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/agent-sandbox/platform/internal/model"
	"github.com/agent-sandbox/platform/internal/repository"
)

// PricingCache is an in-memory cache for model pricing with a 5-minute TTL
type PricingCache struct {
	repo      *repository.BillingRepository
	cache     map[string]*model.ModelPricing // "provider:model" -> pricing
	mu        sync.RWMutex
	lastFetch time.Time
	ttl       time.Duration
}

// NewPricingCache creates a new pricing cache
func NewPricingCache(repo *repository.BillingRepository) *PricingCache {
	return &PricingCache{
		repo:  repo,
		cache: make(map[string]*model.ModelPricing),
		ttl:   5 * time.Minute,
	}
}

// GetPricing returns pricing for a specific provider and model
func (c *PricingCache) GetPricing(provider, modelName string) (*model.ModelPricing, error) {
	c.mu.RLock()
	key := provider + ":" + modelName
	if p, ok := c.cache[key]; ok && time.Since(c.lastFetch) < c.ttl {
		c.mu.RUnlock()
		return p, nil
	}
	c.mu.RUnlock()

	// Cache miss or TTL expired -> refresh from DB
	return c.refresh(key)
}

func (c *PricingCache) refresh(targetKey string) (*model.ModelPricing, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ctx := context.Background()
	models, err := c.repo.ListActiveModels(ctx)
	if err != nil {
		return nil, err
	}

	c.cache = make(map[string]*model.ModelPricing)
	for _, m := range models {
		key := m.Provider + ":" + m.ModelName
		c.cache[key] = m
	}
	c.lastFetch = time.Now()

	if p, ok := c.cache[targetKey]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("pricing not found: %s", targetKey)
}

// Invalidate forces the cache to expire (called when admin updates pricing)
func (c *PricingCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastFetch = time.Time{} // Force TTL expiry
}
