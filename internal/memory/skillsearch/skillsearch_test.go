package skillsearch_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-GenericAgent/go-GenericAgent/internal/memory/skillsearch"
)

// ── QualityScore ──────────────────────────────────────────────────────────────

func TestQualityScore_ZeroMarks(t *testing.T) {
	s := skillsearch.SkillIndex{}
	if got := s.QualityScore(); got != 0.0 {
		t.Errorf("got %v, want 0.0", got)
	}
}

func TestQualityScore_FullMarks(t *testing.T) {
	// All dimensions = 10 → 10*0.3 + 10*0.3 + 10*0.4 = 10.0
	s := skillsearch.SkillIndex{Clarity: 10, Completeness: 10, Actionability: 10}
	if got := s.QualityScore(); got != 10.0 {
		t.Errorf("got %v, want 10.0", got)
	}
}

func TestQualityScore_ClarityWeight(t *testing.T) {
	// clarity only → 10*0.3 = 3.0
	s := skillsearch.SkillIndex{Clarity: 10}
	if got := s.QualityScore(); got != 3.0 {
		t.Errorf("clarity=10: got %v, want 3.0", got)
	}
}

func TestQualityScore_CompletenessWeight(t *testing.T) {
	// completeness only → 10*0.3 = 3.0
	s := skillsearch.SkillIndex{Completeness: 10}
	if got := s.QualityScore(); got != 3.0 {
		t.Errorf("completeness=10: got %v, want 3.0", got)
	}
}

func TestQualityScore_ActionabilityWeight(t *testing.T) {
	// actionability only → 10*0.4 = 4.0
	s := skillsearch.SkillIndex{Actionability: 10}
	if got := s.QualityScore(); got != 4.0 {
		t.Errorf("actionability=10: got %v, want 4.0", got)
	}
}

func TestQualityScore_Mixed(t *testing.T) {
	// clarity=5, completeness=5, actionability=5 → 5*0.3+5*0.3+5*0.4 = 5.0
	s := skillsearch.SkillIndex{Clarity: 5, Completeness: 5, Actionability: 5}
	if got := s.QualityScore(); got != 5.0 {
		t.Errorf("got %v, want 5.0", got)
	}
}

func TestQualityScore_WeightsSum(t *testing.T) {
	// Verify the three weights (0.3, 0.3, 0.4) sum to 1.0
	// by checking that equal-100 values give score=100
	s := skillsearch.SkillIndex{Clarity: 100, Completeness: 100, Actionability: 100}
	if got := s.QualityScore(); got != 100.0 {
		t.Errorf("weights don't sum to 1.0: got %v, want 100.0", got)
	}
}

// ── Search via httptest ───────────────────────────────────────────────────────

func TestSearch_ReturnsResults(t *testing.T) {
	// Stand up a mock skill-search API
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []any{
				map[string]any{
					"skill": map[string]any{
						"id":    "bash",
						"title": "Bash basics",
					},
					"final_score": 0.9,
				},
			},
		})
	}))
	defer srv.Close()
	t.Setenv("SKILL_SEARCH_API", srv.URL)

	results, err := skillsearch.Search("bash", skillsearch.SearchOptions{TopK: 1})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
}

func TestSearch_APIError_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("SKILL_SEARCH_API", srv.URL)

	_, err := skillsearch.Search("query", skillsearch.SearchOptions{})
	if err == nil {
		t.Error("expected error for 500 response, got nil")
	}
}

func TestGetStats_ReturnsData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"total": 42})
	}))
	defer srv.Close()
	t.Setenv("SKILL_SEARCH_API", srv.URL)

	stats, err := skillsearch.GetStats(nil)
	if err != nil {
		t.Fatalf("GetStats: %v", err)
	}
	if stats["total"] == nil {
		t.Errorf("expected 'total' key in stats, got %v", stats)
	}
}

// ── FormatResults ─────────────────────────────────────────────────────────────

func TestFormatResults_EmptyResults(t *testing.T) {
	env := skillsearch.Environment{OS: "linux", Shell: "bash"}
	got := skillsearch.FormatResults(nil, env, "test query")
	if !strings.Contains(got, "test query") {
		t.Errorf("expected query in output, got %q", got)
	}
	if !strings.Contains(got, "未找到") {
		t.Errorf("expected no-results message, got %q", got)
	}
}

func TestFormatResults_OneResult_HasName(t *testing.T) {
	env := skillsearch.Environment{OS: "windows", Shell: "powershell"}
	results := []skillsearch.SearchResult{
		{
			Skill: skillsearch.SkillIndex{
				Name:           "my-skill",
				Key:            "skills/my-skill",
				Category:       "automation",
				Tags:           []string{"a", "b"},
				OneLineSummary: "Does something useful",
				AutonomousSafe: true,
				Clarity:        8,
				Completeness:   7,
				Actionability:  9,
				Form:           "sop",
			},
			Relevance:    0.9,
			Quality:      8.1,
			FinalScore:   0.85,
			MatchReasons: []string{"keyword match"},
		},
	}
	got := skillsearch.FormatResults(results, env, "automation")
	if !strings.Contains(got, "my-skill") {
		t.Errorf("expected skill name in output, got %q", got)
	}
	if !strings.Contains(got, "keyword match") {
		t.Errorf("expected match reason in output, got %q", got)
	}
}

func TestFormatResults_WarningsIncluded(t *testing.T) {
	env := skillsearch.Environment{OS: "macos", Shell: "zsh"}
	results := []skillsearch.SearchResult{
		{
			Skill:      skillsearch.SkillIndex{Name: "risky-skill"},
			FinalScore: 0.5,
			Warnings:   []string{"⚠️ blast radius: high"},
		},
	}
	got := skillsearch.FormatResults(results, env, "q")
	if !strings.Contains(got, "blast radius") {
		t.Errorf("expected warning in output, got %q", got)
	}
}

// ── DetectEnvironment ─────────────────────────────────────────────────────────

func TestDetectEnvironment_ReturnsNonEmpty(t *testing.T) {
	env := skillsearch.DetectEnvironment()
	if env.OS == "" {
		t.Error("DetectEnvironment: OS should not be empty")
	}
	if env.Shell == "" {
		t.Error("DetectEnvironment: Shell should not be empty")
	}
}
