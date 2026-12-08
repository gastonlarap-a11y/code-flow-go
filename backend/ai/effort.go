package ai

import (
	"slices"
	"strings"
)

// How hard a model is asked to think (AI-064): its reasoning effort, which the two CLIs that take
// one call the same things.
//
// Measured, not remembered. Claude Code 2.1.337 answers an unknown `--effort` with "Valid values:
// low, medium, high, xhigh, max". The catalogue codex-cli 0.153.2 keeps (`models_cache.json`)
// gives every listed model `supported_reasoning_levels` of low, medium, high, xhigh and max, and
// `model_reasoning_effort` is the configuration key `codex exec -c` overrides.
//
// agy 1.5.25 takes `--effort` beside a model that does not already name a level (agyEffort), and
// which levels depends on the model's family: asked for one it lacks it answers "gemini-4-hydrogen
// has no "max" effort (available: low, medium, high, xhigh)", and for Carbon "available: low,
// medium, high". So Gemini is offered the three every family that has an effort shares; a family
// with none (the Orchestrator) still refuses, in agy's own words. OpenCode is offered none until
// somebody measures its.
//
// The renderer's copy is `frontend/src/lib/agents/effort.ts`; a test holds the two together.
var effortLevels = map[string][]string{
	"claude": {"low", "medium", "high", "xhigh", "max"},
	"codex":  {"low", "medium", "high", "xhigh", "max"},
	"gemini": {"low", "medium", "high"},
}

// EffortLevels are the efforts provider's CLI takes, lowest first; none for an engine that takes
// none. Never nil, so a caller that hands it on never writes `null`.
func EffortLevels(provider string) []string {
	return append(make([]string, 0, 5), effortLevels[strings.ToLower(strings.TrimSpace(provider))]...)
}

// EffortFor is the effort to hand provider's CLI for the one asked: level itself when the engine
// takes it, "" — the engine's own default — when it takes none or does not know that one.
//
// Dropped, never refused: an effort travels with a task's template and a workspace's agents, and
// those outlive the engine they were written for. A template made on Claude runs on OpenCode.
func EffortFor(provider, level string) string {
	level = strings.ToLower(strings.TrimSpace(level))
	if level == "" || !slices.Contains(effortLevels[strings.ToLower(strings.TrimSpace(provider))], level) {
		return ""
	}
	return level
}
