package chatpipeline

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/config"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// Exercise the final model call, including saved configuration, inherited
// templates, intent overrides, source handles and a continued conversation.
func TestGamelibIdentityReachesQuickAnswerModel(t *testing.T) {
	read := func(name string) []config.PromptTemplate {
		body, err := os.ReadFile("../../../../config/prompt_templates/" + name + ".yaml")
		require.NoError(t, err)
		var file struct {
			Templates []config.PromptTemplate `yaml:"templates"`
		}
		require.NoError(t, yaml.Unmarshal(body, &file))
		return file.Templates
	}
	cfg := &config.Config{PromptTemplates: &config.PromptTemplatesConfig{
		SystemPrompt: read("system_prompt"), ContextTemplate: read("context_template"),
	}}
	intents := read("intent_prompts")
	global := map[string]string{}
	for _, template := range intents {
		global[template.ID] = template.Content
	}
	type scenario struct {
		name, system, intentOverride string
		intent                       types.QueryIntent
	}
	cases := []scenario{
		{name: "inherited template", intent: types.IntentKBSearch},
		{name: "saved custom text", system: "You are Gamelib. Keep SAVED_RULE. Default language: {{language}}.", intent: types.IntentKBSearch},
		{name: "saved intent override", intent: types.IntentFollowUp, intentOverride: "You are Gamelib. Keep SAVED_INTENT. Respond in {{language}}."},
	}
	for _, template := range intents {
		cases = append(cases, scenario{name: "intent/" + template.ID, intent: types.QueryIntent(template.ID)})
	}
	company := regexp.MustCompile(`(?i)tencent|腾讯|騰訊`)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original := types.CustomAgentConfig{
				AgentMode: types.AgentModeQuickAnswer, SystemPromptID: "default_kb",
				ContextTemplateID: "default_context", SystemPrompt: tc.system,
				IntentPrompts: map[string]string{string(tc.intent): tc.intentOverride},
			}
			encoded, err := json.Marshal(original)
			require.NoError(t, err)
			var saved types.CustomAgentConfig
			require.NoError(t, json.Unmarshal(encoded, &saved))
			system, contextTemplate := cfg.ResolveCustomAgentPrompts(&types.CustomAgent{Config: saved})
			require.NotEmpty(t, system)
			cm := &types.ChatManage{
				PipelineRequest: types.PipelineRequest{
					Query: "请继续回答", Language: "zh-CN", IntentPromptOverrides: saved.IntentPrompts,
					SummaryConfig: types.SummaryConfig{Prompt: system, ContextTemplate: contextTemplate},
				},
				PipelineState: types.PipelineState{
					Intent:  tc.intent,
					History: []*types.History{{Query: "用户原文：腾讯年度报告", Answer: "保留历史答案"}},
				},
			}
			if cm.NeedsRetrieval() {
				cm.MergeResult = []*types.SearchResult{{ID: "source-chunk", KnowledgeID: "source-doc", KnowledgeBaseID: "source-kb", KnowledgeTitle: "Evidence", Content: "VERIFIED_EVIDENCE"}}
			} else {
				require.True(t, applyIntentPromptOverride(cm, global))
			}
			next := func() *PluginError { return nil }
			require.Nil(t, (&PluginIntoChatMessage{}).OnEvent(t.Context(), types.INTO_CHAT_MESSAGE, cm, next))
			model := &scriptedChat{replies: []string{"Gamelib answer"}}
			completion := &PluginChatCompletion{modelService: &stubModelService{model: model}}
			require.Nil(t, completion.OnEvent(t.Context(), types.CHAT_COMPLETION, cm, next))
			require.Len(t, model.calls, 1)
			messages := model.calls[0]
			require.Equal(t, "system", messages[0].Role)
			require.Contains(t, messages[0].Content, "Gamelib")
			require.False(t, company.MatchString(messages[0].Content))
			require.NotContains(t, messages[0].Content, "{{language}}")
			require.NotContains(t, messages[0].Content, "{{current_time}}")
			require.Equal(t, "用户原文：腾讯年度报告", messages[1].Content)
			require.Equal(t, "保留历史答案", messages[2].Content)
			if tc.system != "" {
				require.Contains(t, messages[0].Content, "SAVED_RULE")
			}
			if tc.intentOverride != "" {
				require.Contains(t, messages[0].Content, "SAVED_INTENT")
			}
			if cm.NeedsRetrieval() {
				require.Contains(t, messages[len(messages)-1].Content, "VERIFIED_EVIDENCE")
				require.Contains(t, messages[len(messages)-1].Content, `<chunk id="chunk://1"`)
			}
			require.False(t, strings.Contains(cm.UserContent, "{{query}}"))
			require.Equal(t, original.SystemPrompt, saved.SystemPrompt)
		})
	}
}
