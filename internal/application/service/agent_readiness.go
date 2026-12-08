package service

import (
	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	"github.com/JORDYNing/KnowBase/internal/types"
)

// agentRequiresRerankModel matches the retrieval tools and KB selection used at runtime.
func agentRequiresRerankModel(agent *types.CustomAgent) bool {
	if agent == nil || agent.Config.KBSelectionMode == "none" {
		return false
	}
	for _, tool := range tools.EffectiveAllowedTools(agent.Config.AllowedTools) {
		if tools.SuccessorToolName(tool) == tools.ToolSearchKnowledge {
			return true
		}
	}
	return false
}
