package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/agent/tools"
	"github.com/JORDYNing/KnowBase/internal/config"
	"github.com/JORDYNing/KnowBase/internal/models/chat"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestProductPromptTemplatesHaveNoCompanyAttribution(t *testing.T) {
	company := regexp.MustCompile(`(?i)tencent|腾讯|騰訊|テンセント|텐센트`)
	files, err := filepath.Glob("../../config/prompt_templates/*.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		body, err := os.ReadFile(file)
		require.NoError(t, err)
		var templates struct {
			Templates []config.PromptTemplate `yaml:"templates"`
		}
		require.NoError(t, yaml.Unmarshal(body, &templates))
		for _, template := range templates.Templates {
			t.Run(filepath.Base(file)+"/"+template.ID, func(t *testing.T) {
				require.False(t, company.MatchString(template.Content), "product instructions must not claim another company identity")
				identityTemplate := filepath.Base(file) == "agent_system_prompt.yaml" || filepath.Base(file) == "system_prompt.yaml" || filepath.Base(file) == "intent_prompts.yaml" || filepath.Base(file) == "fallback.yaml"
				if identityTemplate && strings.Contains(template.Content, "You are ") {
					require.Contains(t, template.Content, "Gamelib")
				}
			})
		}
	}
}

func TestProductIdentityReachesModelAndPreservesConversationData(t *testing.T) {
	body, err := os.ReadFile("../../config/prompt_templates/agent_system_prompt.yaml")
	require.NoError(t, err)
	var templates struct {
		Templates []config.PromptTemplate `yaml:"templates"`
	}
	require.NoError(t, yaml.Unmarshal(body, &templates))
	cfg := &config.Config{PromptTemplates: &config.PromptTemplatesConfig{AgentSystemPrompt: templates.Templates}}
	company := regexp.MustCompile(`(?i)tencent|腾讯|騰訊`)
	const historyText = "用户资料原文：腾讯年度报告。Keep this quotation unchanged."
	for _, template := range templates.Templates {
		t.Run(template.ID, func(t *testing.T) {
			model := &mockChat{responses: []mockResponse{{chunks: []types.StreamResponse{{
				ResponseType: types.ResponseTypeAnswer, Content: "Hello.", Done: true, FinishReason: "stop",
			}}}}}
			engine := newTestEngine(t, model)
			engine.toolRegistry = tools.NewToolRegistry()
			engine.toolRegistry.RegisterTool(tools.NewTodoWriteTool())
			agent := &types.CustomAgent{Config: types.CustomAgentConfig{
				AgentMode: "smart-reasoning", SystemPromptID: template.ID,
			}}
			engine.systemPromptTemplate, _ = cfg.ResolveCustomAgentPrompts(agent)
			require.Equal(t, template.Content, engine.systemPromptTemplate)
			if template.ID == "skill_installer" {
				engine.config.EnableSkillInstallMode(types.BuiltinSkillInstallerID, "/opt/gamelib/skills/demo")
			}
			history := []chat.Message{{Role: "user", Content: historyText}}
			_, err := engine.Execute(t.Context(), "identity-session", "identity-message", "Hello", history)
			require.NoError(t, err)
			require.NotEmpty(t, model.calls)
			var system, userData string
			for _, message := range model.calls[0] {
				if message.Role == "system" {
					system += message.Content
				} else if message.Role == "user" {
					userData += message.Content
				}
			}
			require.Contains(t, system, "Gamelib")
			require.False(t, company.MatchString(system))
			require.Contains(t, userData, historyText, "branding must not rewrite user or historical source material")
			for _, options := range model.opts {
				for _, tool := range options.Tools {
					require.False(t, company.MatchString(tool.Function.Description))
				}
			}
			require.Equal(t, historyText, history[0].Content)
		})
	}
}
