package agent

import (
	"fmt"
	"sync"

	"github.com/agent-sandbox/platform/internal/model"
)

// Registry manages agent templates
type Registry struct {
	agents map[string]*model.Agent
	mu     sync.RWMutex
}

// NewRegistry creates a new agent registry
func NewRegistry() *Registry {
	return &Registry{
		agents: make(map[string]*model.Agent),
	}
}

// Register adds an agent to the registry
func (r *Registry) Register(agent *model.Agent) error {
	if agent == nil {
		return fmt.Errorf("agent cannot be nil")
	}
	if agent.ID == "" {
		return fmt.Errorf("agent ID cannot be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.agents[agent.ID] = agent
	return nil
}

// GetAgent retrieves an agent by ID
func (r *Registry) GetAgent(id string) (*model.Agent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	agent, exists := r.agents[id]
	if !exists {
		return nil, fmt.Errorf("agent not found: %s", id)
	}

	return agent, nil
}

// Unregister removes an agent from the registry
func (r *Registry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.agents, id)
}

// ListAgents returns all registered agents
func (r *Registry) ListAgents() []*model.Agent {
	r.mu.RLock()
	defer r.mu.RUnlock()

	agents := make([]*model.Agent, 0, len(r.agents))
	for _, agent := range r.agents {
		agents = append(agents, agent)
	}

	return agents
}

// LoadAgentsFromDirectory loads agents from a directory and registers them
func (r *Registry) LoadAgentsFromDirectory(dirPath string) error {
	agents, err := LoadAgentsFromDirectory(dirPath)
	if err != nil {
		return fmt.Errorf("failed to load agents: %w", err)
	}

	for _, agent := range agents {
		if err := r.Register(agent); err != nil {
			return fmt.Errorf("failed to register agent %s: %w", agent.ID, err)
		}
	}

	return nil
}
