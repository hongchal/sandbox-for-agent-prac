package skill

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/agent-sandbox/platform/internal/model"
)

// validSkillName allows only lowercase alphanumeric, hyphens, and underscores.
// This prevents path traversal attacks (e.g. "../../etc") in skill names.
var validSkillName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Loader reads skill definitions from the skills/ directory.
type Loader struct {
	skillsDir string
}

// NewLoader creates a Loader that reads from the given directory.
// The directory should contain subdirectories, each with a SKILL.md file.
func NewLoader(skillsDir string) *Loader {
	return &Loader{skillsDir: skillsDir}
}

// LoadAll reads all available skills from the skills/ directory.
// Each skill is a subdirectory containing a SKILL.md with YAML frontmatter.
func (l *Loader) LoadAll() ([]model.SkillDefinition, error) {
	entries, err := os.ReadDir(l.skillsDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read skills directory %s: %w", l.skillsDir, err)
	}

	var skills []model.SkillDefinition
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// Validate directory name to prevent path traversal
		if !validSkillName.MatchString(entry.Name()) {
			continue
		}

		skillMD := filepath.Join(l.skillsDir, entry.Name(), "SKILL.md")
		if _, err := os.Stat(skillMD); err != nil {
			continue // Skip directories without SKILL.md or inaccessible
		}

		def, err := parseSkillMD(skillMD, entry.Name())
		if err != nil {
			// Log but don't fail: skip malformed skills
			fmt.Fprintf(os.Stderr, "[skill/loader] Warning: failed to parse %s: %v\n", skillMD, err)
			continue
		}
		def.Path = filepath.Join(l.skillsDir, entry.Name())
		skills = append(skills, def)
	}

	return skills, nil
}

// GetSkill returns a single skill definition by name.
// Returns an error if the name is invalid or the skill doesn't exist.
func (l *Loader) GetSkill(name string) (*model.SkillDefinition, error) {
	if !validSkillName.MatchString(name) {
		return nil, fmt.Errorf("invalid skill name %q", name)
	}

	skillDir := filepath.Join(l.skillsDir, name)
	skillMD := filepath.Join(skillDir, "SKILL.md")

	if _, err := os.Stat(skillMD); err != nil {
		return nil, fmt.Errorf("skill %q not found", name)
	}

	def, err := parseSkillMD(skillMD, name)
	if err != nil {
		return nil, fmt.Errorf("failed to parse skill %q: %w", name, err)
	}
	def.Path = skillDir
	return &def, nil
}

// GetSkillDir returns the filesystem path for a skill.
// Returns empty string if the name is invalid.
func (l *Loader) GetSkillDir(name string) string {
	if !validSkillName.MatchString(name) {
		return ""
	}
	return filepath.Join(l.skillsDir, name)
}

// parseSkillMD extracts name and description from SKILL.md YAML frontmatter.
//
// Expected format:
//
//	---
//	name: pptx
//	description: "Use this skill when..."
//	---
func parseSkillMD(path, fallbackName string) (model.SkillDefinition, error) {
	f, err := os.Open(path)
	if err != nil {
		return model.SkillDefinition{}, err
	}
	defer f.Close()

	def := model.SkillDefinition{
		Name: fallbackName,
	}

	scanner := bufio.NewScanner(f)
	inFrontmatter := false
	lineCount := 0

	for scanner.Scan() {
		line := scanner.Text()
		lineCount++

		// Only parse first 50 lines (frontmatter should be at the top)
		if lineCount > 50 {
			break
		}

		trimmed := strings.TrimSpace(line)

		if trimmed == "---" {
			if !inFrontmatter {
				inFrontmatter = true
				continue
			}
			// End of frontmatter
			break
		}

		if !inFrontmatter {
			continue
		}

		if strings.HasPrefix(trimmed, "name:") {
			val := strings.TrimPrefix(trimmed, "name:")
			val = strings.TrimSpace(val)
			val = strings.Trim(val, `"'`)
			// Only accept names matching the safe pattern
			if val != "" && validSkillName.MatchString(val) {
				def.Name = val
			}
		} else if strings.HasPrefix(trimmed, "description:") {
			val := strings.TrimPrefix(trimmed, "description:")
			val = strings.TrimSpace(val)
			val = strings.Trim(val, `"'`)
			def.Description = val
		}
	}

	return def, scanner.Err()
}
