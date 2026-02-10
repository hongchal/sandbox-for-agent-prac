package agent

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/agent-sandbox/platform/internal/model"
	"gopkg.in/yaml.v3"
)

// AgentDefinition represents the YAML structure of an agent definition file
type AgentDefinition struct {
	ID          string              `yaml:"id"`
	Name        string              `yaml:"name"`
	Description string              `yaml:"description"`
	Version     string              `yaml:"version"`
	Spec        AgentDefinitionSpec `yaml:"spec"`
}

// AgentDefinitionSpec matches the spec section in YAML
type AgentDefinitionSpec struct {
	LLM          model.LLMConfig     `yaml:"llm"`
	SystemPrompt string              `yaml:"system_prompt"`
	Tools        []model.Tool        `yaml:"tools"`
	Runtime      model.RuntimeConfig `yaml:"runtime"`
}

// LoadAgent loads an agent definition from a YAML file
func LoadAgent(filePath string) (*model.Agent, error) {
	// Read the YAML file
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read agent file: %w", err)
	}

	// Parse YAML
	var def AgentDefinition
	if err := yaml.Unmarshal(data, &def); err != nil {
		return nil, fmt.Errorf("failed to parse YAML: %w", err)
	}

	// Validate required fields
	if def.ID == "" {
		return nil, fmt.Errorf("agent id is required")
	}
	if def.Name == "" {
		return nil, fmt.Errorf("agent name is required")
	}
	if def.Version == "" {
		return nil, fmt.Errorf("agent version is required")
	}

	// prompt.md 로드: agent.yaml과 같은 디렉토리에 prompt.md가 있으면 로드
	// 에이전트별 고유 프롬프트로 사용됩니다.
	systemPrompt := def.Spec.SystemPrompt // YAML에 인라인으로 있으면 우선 사용
	if systemPrompt == "" {
		promptPath := filepath.Join(filepath.Dir(filePath), "prompt.md")
		if promptData, err := os.ReadFile(promptPath); err == nil {
			systemPrompt = strings.TrimSpace(string(promptData))
			log.Printf("Loaded agent prompt from %s (%d chars)", promptPath, len(systemPrompt))
		}
	}

	// Convert to model.Agent
	agent := &model.Agent{
		ID:          def.ID,
		Name:        def.Name,
		Description: def.Description,
		Version:     def.Version,
		Status:      model.AgentStatusActive,
		Spec: model.AgentSpec{
			LLM:          def.Spec.LLM,
			SystemPrompt: systemPrompt,
			Tools:        def.Spec.Tools,
			Runtime:      def.Spec.Runtime,
		},
	}

	return agent, nil
}

// LoadAgentsFromDirectory loads all agent definitions from a directory
func LoadAgentsFromDirectory(dirPath string) ([]*model.Agent, error) {
	var agents []*model.Agent

	// Read directory entries
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	// Process each entry
	for _, entry := range entries {
		if entry.IsDir() {
			// Look for agent.yaml in subdirectories (local dev: agents/code-generator/agent.yaml)
			agentPath := filepath.Join(dirPath, entry.Name(), "agent.yaml")
			if _, err := os.Stat(agentPath); err == nil {
				agent, err := LoadAgent(agentPath)
				if err != nil {
					log.Printf("Warning: failed to load agent from %s: %v", agentPath, err)
					continue
				}
				agents = append(agents, agent)
			}
		} else if filepath.Ext(entry.Name()) == ".yaml" || filepath.Ext(entry.Name()) == ".yml" {
			// Load YAML files directly (K8s ConfigMap: agents/code-generator.yaml)
			agentPath := filepath.Join(dirPath, entry.Name())
			agent, err := LoadAgent(agentPath)
			if err != nil {
				log.Printf("Warning: failed to load agent from %s: %v", agentPath, err)
				continue
			}
			agents = append(agents, agent)
		}
	}

	return agents, nil
}
