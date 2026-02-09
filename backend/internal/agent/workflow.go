package agent

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/smallnest/langgraphgo/graph"
	"github.com/tmc/langchaingo/llms"
)

// --- Safe state access helpers ---

func getStr(state map[string]any, key string) string {
	v, _ := state[key].(string)
	return v
}

func getFloat(state map[string]any, key string) float64 {
	v, _ := state[key].(float64)
	return v
}

func getInt(state map[string]any, key string) int {
	v, _ := state[key].(int)
	return v
}

// NewWorkflowState creates the initial state for a code review workflow
func NewWorkflowState(task string, maxIter int) map[string]any {
	if maxIter <= 0 {
		maxIter = 5
	}
	return map[string]any{
		"task":      task,
		"code":      "",
		"review":    "",
		"score":     0.0,
		"iteration": 0,
		"max_iter":  maxIter,
	}
}

// BuildCodeReviewWorkflow creates a Creator-Reviewer-Scorer-BugFixer graph
func BuildCodeReviewWorkflow(llmModel llms.Model) (*graph.StateRunnable[map[string]any], error) {
	g := graph.NewStateGraph[map[string]any]()

	// Creator node: generates or regenerates code based on task + optional feedback
	g.AddNode("creator", "Code generation", func(ctx context.Context, state map[string]any) (map[string]any, error) {
		task := getStr(state, "task")
		review := getStr(state, "review")

		prompt := fmt.Sprintf("You are a code generator. Generate code for the following task.\n\nTask: %s", task)
		if review != "" {
			prompt += fmt.Sprintf("\n\nPrevious review feedback:\n%s\n\nPlease fix the issues and regenerate the code.", review)
		}

		resp, err := llmModel.Call(ctx, prompt)
		if err != nil {
			return nil, err
		}

		state["code"] = resp
		state["iteration"] = getInt(state, "iteration") + 1
		return state, nil
	})

	// Reviewer node: reviews the generated code
	g.AddNode("reviewer", "Code review", func(ctx context.Context, state map[string]any) (map[string]any, error) {
		code := getStr(state, "code")
		prompt := fmt.Sprintf("You are a code reviewer. Review the following code for quality, bugs, and best practices. Provide specific actionable feedback.\n\nCode:\n%s", code)

		resp, err := llmModel.Call(ctx, prompt)
		if err != nil {
			return nil, err
		}

		state["review"] = resp
		return state, nil
	})

	// Scorer node: assigns a numeric score (0-100)
	g.AddNode("scorer", "Quality scoring", func(ctx context.Context, state map[string]any) (map[string]any, error) {
		code := getStr(state, "code")
		review := getStr(state, "review")
		prompt := fmt.Sprintf("Score the following code on a scale of 0-100. Respond with ONLY the numeric score.\n\nCode:\n%s\n\nReview:\n%s", code, review)

		resp, err := llmModel.Call(ctx, prompt)
		if err != nil {
			return nil, err
		}

		score := parseScore(resp)
		state["score"] = score
		return state, nil
	})

	// BugFixer node: fixes issues identified by the reviewer
	g.AddNode("bugfixer", "Bug fixing", func(ctx context.Context, state map[string]any) (map[string]any, error) {
		code := getStr(state, "code")
		review := getStr(state, "review")
		prompt := fmt.Sprintf("You are a bug fixer. Fix the following code based on the review feedback.\n\nCode:\n%s\n\nReview:\n%s\n\nReturn only the fixed code.", code, review)

		resp, err := llmModel.Call(ctx, prompt)
		if err != nil {
			return nil, err
		}

		state["code"] = resp
		return state, nil
	})

	// Wire the graph edges
	g.SetEntryPoint("creator")
	g.AddEdge("creator", "reviewer")
	g.AddEdge("reviewer", "scorer")

	// Conditional: if score >= 80 OR max iterations reached -> END, else -> bugfixer
	g.AddConditionalEdge("scorer", func(ctx context.Context, state map[string]any) string {
		score := getFloat(state, "score")
		iteration := getInt(state, "iteration")
		maxIter := getInt(state, "max_iter")
		if maxIter == 0 {
			maxIter = 5
		}

		if score >= 80.0 || iteration >= maxIter {
			return graph.END
		}
		return "bugfixer"
	})

	g.AddEdge("bugfixer", "creator")

	return g.Compile()
}

// parseScore extracts a numeric score (0-100) from an LLM response
func parseScore(resp string) float64 {
	re := regexp.MustCompile(`(\d+(?:\.\d+)?)`)
	matches := re.FindStringSubmatch(strings.TrimSpace(resp))
	if len(matches) < 2 {
		return 0
	}
	score, err := strconv.ParseFloat(matches[1], 64)
	if err != nil {
		return 0
	}
	if score > 100 {
		score = 100
	}
	return score
}
