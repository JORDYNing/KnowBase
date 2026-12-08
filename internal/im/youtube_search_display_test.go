package im

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestYouTubeSearchToolDisplay(t *testing.T) {
	step := IMToolStep{ToolName: "youtube_search", Success: true,
		Arguments: map[string]any{"query": "game design"}, Data: map[string]interface{}{"count": 2}}
	require.Equal(t, "YouTube 搜索：「game design」 · 找到 2 个相关视频", FormatIMToolLine(step))
	step.Data["count"] = 0
	require.Contains(t, FormatIMToolLine(step), "未找到相关视频")
	step.Success = false
	require.Contains(t, FormatIMToolLine(step), "YouTube 搜索失败")
	require.NotContains(t, FormatIMToolLine(step), "未找到")
}
