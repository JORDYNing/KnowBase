package feishu

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/JORDYNing/KnowBase/internal/im"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

func stringPtr(s string) *string { return &s }

func TestConvertEventPreservesUnmentionedGroupMessage(t *testing.T) {
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Message: &larkim.EventMessage{
				MessageType: stringPtr("text"),
				ChatType:    stringPtr("group"),
				ChatId:      stringPtr("oc_group"),
				MessageId:   stringPtr("om_message"),
				Content:     stringPtr(`{"text":"知识库最新文档"}`),
			},
			Sender: &larkim.EventSender{
				SenderId: &larkim.UserId{OpenId: stringPtr("ou_sender")},
			},
		},
	}

	if got := convertEvent(RegionFeishu, "ou_bot", event); got == nil || got.ThreadID != "om_message" || len(got.MentionedUserIDs) != 0 {
		t.Fatalf("unexpected unmentioned group message: %+v", got)
	}
}

func TestConvertEventKeepsGroupMessageThatMentionsBot(t *testing.T) {
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Message: &larkim.EventMessage{
				MessageType: stringPtr("text"),
				ChatType:    stringPtr("group"),
				ChatId:      stringPtr("oc_group"),
				MessageId:   stringPtr("om_message"),
				RootId:      stringPtr("om_root"),
				Content:     stringPtr(`{"text":"@_user_1 亚信有什么ai安全产品"}`),
				Mentions: []*larkim.MentionEvent{{
					Key:           stringPtr("@_user_1"),
					MentionedType: stringPtr("bot"),
					Name:          stringPtr("Gamelib"),
					Id:            &larkim.UserId{OpenId: stringPtr("ou_bot")},
				}},
			},
			Sender: &larkim.EventSender{
				SenderId: &larkim.UserId{OpenId: stringPtr("ou_sender")},
			},
		},
	}

	got := convertEvent(RegionFeishu, "ou_bot", event)
	if got == nil {
		t.Fatal("convertEvent() returned nil for group message that mentions the bot")
	}
	if got.ThreadID != "om_root" {
		t.Fatalf("ThreadID = %q, want om_root", got.ThreadID)
	}
	if got.Content != "亚信有什么ai安全产品" {
		t.Fatalf("Content = %q, want %q", got.Content, "亚信有什么ai安全产品")
	}
	if got.ChatType != im.ChatTypeGroup {
		t.Fatalf("ChatType = %q, want %q", got.ChatType, im.ChatTypeGroup)
	}
}

func TestConvertEventPreservesOtherBotMention(t *testing.T) {
	event := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Message: &larkim.EventMessage{
				MessageType: stringPtr("text"),
				ChatType:    stringPtr("group"),
				ChatId:      stringPtr("oc_group"),
				MessageId:   stringPtr("om_message"),
				Content:     stringPtr(`{"text":"@_user_1 hello"}`),
				Mentions: []*larkim.MentionEvent{{
					Key:           stringPtr("@_user_1"),
					MentionedType: stringPtr("bot"),
					Name:          stringPtr("OtherBot"),
					Id:            &larkim.UserId{OpenId: stringPtr("ou_other_bot")},
				}},
			},
			Sender: &larkim.EventSender{
				SenderId: &larkim.UserId{OpenId: stringPtr("ou_sender")},
			},
		},
	}

	if got := convertEvent(RegionFeishu, "ou_bot", event); got == nil || len(got.MentionedUserIDs) != 1 || got.MentionedUserIDs[0] != "ou_other_bot" {
		t.Fatalf("other bot mention lost: %+v", got)
	}
}

func TestConvertEventResolvesMentions(t *testing.T) {
	tests := []struct {
		name     string
		chatType string
		msgType  string
		content  string
		mentions []*larkim.MentionEvent
		want     string
	}{
		{
			name:     "direct text names the mentioned person",
			chatType: "p2p", msgType: "text",
			content: `{"text":"@_user_1 能获取到信息吗？"}`,
			mentions: []*larkim.MentionEvent{{
				Key: stringPtr("@_user_1"), Name: stringPtr("李朝盛"),
				Id: &larkim.UserId{OpenId: stringPtr("ou_person")},
			}},
			want: "@李朝盛 能获取到信息吗？",
		},
		{
			name:     "group text retains a person before the bot",
			chatType: "group", msgType: "text",
			content: `{"text":"@_user_1 @_user_2 请查询"}`,
			mentions: []*larkim.MentionEvent{
				{Key: stringPtr("@_user_1"), Name: stringPtr("王五"), Id: &larkim.UserId{OpenId: stringPtr("ou_person")}},
				{
					Key: stringPtr("@_user_2"), Name: stringPtr("Gamelib"), MentionedType: stringPtr("bot"),
					Id: &larkim.UserId{OpenId: stringPtr("ou_bot")},
				},
			},
			want: "@王五 请查询",
		},
		{
			name:     "post retains people and everyone but removes this bot",
			chatType: "group", msgType: "post",
			content: `{"content":[[{"tag":"at","user_id":"ou_person"},{"tag":"text","text":" 请查询 "},` +
				`{"tag":"at","user_id":"ou_bot"},{"tag":"at","user_id":"all"}]]}`,
			mentions: []*larkim.MentionEvent{
				{Key: stringPtr("@_user_1"), Name: stringPtr("王五"), Id: &larkim.UserId{OpenId: stringPtr("ou_person")}},
				{
					Key: stringPtr("@_user_2"), Name: stringPtr("Gamelib"), MentionedType: stringPtr("bot"),
					Id: &larkim.UserId{OpenId: stringPtr("ou_bot")},
				},
			},
			want: "@王五 请查询 @所有人",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := &larkim.P2MessageReceiveV1{Event: &larkim.P2MessageReceiveV1Data{
				Message: &larkim.EventMessage{
					MessageType: &tt.msgType, ChatType: &tt.chatType, ChatId: stringPtr("oc_group"),
					MessageId: stringPtr("om_message"), Content: &tt.content, Mentions: tt.mentions,
				},
			}}
			got := convertEvent(RegionFeishu, "ou_bot", event)
			if got == nil || got.Content != tt.want {
				t.Fatalf("convertEvent() = %+v, want content %q", got, tt.want)
			}
		})
	}
}

func TestConvertPostEventPreservesEmbeddedImage(t *testing.T) {
	content := `{"title":"","content":[[{"tag":"at","user_id":"ou_bot"},` +
		`{"tag":"text","text":"请描述这张图"},{"tag":"img","image_key":"img_v3_abc"}]]}`
	msg := &larkim.EventMessage{Content: &content}

	got := convertPostEvent(RegionFeishu, msg, "ou_user", "oc_group", im.ChatTypeGroup, "om_message", "ou_bot")
	if got == nil {
		t.Fatal("convertPostEvent() returned nil")
	}
	if got.MessageType != im.MessageTypeImage {
		t.Fatalf("MessageType = %q, want %q", got.MessageType, im.MessageTypeImage)
	}
	if got.Content != "请描述这张图" {
		t.Fatalf("Content = %q, want %q", got.Content, "请描述这张图")
	}
	if got.FileKey != "img_v3_abc" {
		t.Fatalf("FileKey = %q, want %q", got.FileKey, "img_v3_abc")
	}
	if got.FileName != "img_v3_abc.png" {
		t.Fatalf("FileName = %q, want %q", got.FileName, "img_v3_abc.png")
	}
}

func TestConvertPostEventPreservesImageWithoutText(t *testing.T) {
	content := `{"title":"","content":[[{"tag":"at","user_id":"ou_bot"},{"tag":"img","image_key":"img_v3_only"}]]}`
	msg := &larkim.EventMessage{Content: &content}

	got := convertPostEvent(RegionFeishu, msg, "ou_user", "oc_group", im.ChatTypeGroup, "om_message", "ou_bot")
	if got == nil {
		t.Fatal("convertPostEvent() returned nil")
	}
	if got.MessageType != im.MessageTypeImage {
		t.Fatalf("MessageType = %q, want %q", got.MessageType, im.MessageTypeImage)
	}
	if got.Content != "" {
		t.Fatalf("Content = %q, want empty", got.Content)
	}
	if got.FileKey != "img_v3_only" {
		t.Fatalf("FileKey = %q, want %q", got.FileKey, "img_v3_only")
	}
}

func TestConvertPostEventKeepsTextOnlyPostsAsText(t *testing.T) {
	content := `{"title":"Status","content":[[{"tag":"text","text":"all systems go"}]]}`
	msg := &larkim.EventMessage{Content: &content}

	got := convertPostEvent(RegionFeishu, msg, "ou_user", "oc_group", im.ChatTypeGroup, "om_message", "ou_bot")
	if got == nil {
		t.Fatal("convertPostEvent() returned nil")
	}
	if got.MessageType != im.MessageTypeText {
		t.Fatalf("MessageType = %q, want %q", got.MessageType, im.MessageTypeText)
	}
	if got.Content != "Status\nall systems go" {
		t.Fatalf("Content = %q, want %q", got.Content, "Status\\nall systems go")
	}
	if got.FileKey != "" {
		t.Fatalf("FileKey = %q, want empty", got.FileKey)
	}
}

func TestPostFileAttachments(t *testing.T) {
	payload := `{"title":"","content":[[{"tag":"text","text":"上传文件","style":[]}]],"content_v2":[[{"tag":"text","text":"上传文件","style":[]}]],"files":[{"file_key":"file_v3_x","file_name":"测试.md","is_folder":false}]}`
	for _, tc := range []struct {
		name, content, text, fileKey, fileName string
		messageType                            im.MessageType
	}{
		{"file with text", payload, "上传文件", "file_v3_x", "测试.md", im.MessageTypeFile},
		{"localized file", `{"zh_cn":` + payload + `}`, "上传文件", "file_v3_x", "测试.md", im.MessageTypeFile},
		{"file without text", `{"files":[{"file_key":"file_v3_x","file_name":"测试.md","is_folder":false}]}`, "", "file_v3_x", "测试.md", im.MessageTypeFile},
		{"first file", `{"files":[{"file_key":"file_v3_x","file_name":"测试.md"},{"file_key":"file_v3_y","file_name":"second.md"}]}`, "", "file_v3_x", "测试.md", im.MessageTypeFile},
		{"embedded image", `{"content":[[{"tag":"text","text":"图片"},{"tag":"img","image_key":"img_v3_x"}]]}`, "图片", "img_v3_x", "img_v3_x.png", im.MessageTypeImage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, transport := range []string{"websocket", "webhook"} {
				t.Run(transport, func(t *testing.T) {
					var got *im.IncomingMessage
					if transport == "websocket" {
						got = convertPostEvent(RegionFeishu, &larkim.EventMessage{Content: &tc.content}, "ou_user", "oc_group", im.ChatTypeGroup, "om_message", "")
					} else {
						encodedContent, err := json.Marshal(tc.content)
						if err != nil {
							t.Fatal(err)
						}
						body := `{"header":{"event_type":"im.message.receive_v1"},"event":{"sender":{"sender_id":{"open_id":"ou_user"}},"message":{"message_type":"post","message_id":"om_message","root_id":"om_root","chat_type":"group","chat_id":"oc_group","content":` + string(encodedContent) + `}}}`
						ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
						ctx.Request = httptest.NewRequest("POST", "/", strings.NewReader(body))
						got, err = (&Adapter{region: RegionFeishu}).ParseCallback(ctx)
						if err != nil {
							t.Fatal(err)
						}
						if got != nil && got.ThreadID != "om_root" {
							t.Fatalf("ThreadID = %q", got.ThreadID)
						}
					}
					if got == nil {
						t.Fatal("post returned nil")
					}
					if got.MessageType != tc.messageType || got.Content != tc.text || got.FileKey != tc.fileKey || got.FileName != tc.fileName {
						t.Fatalf("unexpected attachment: %+v", got)
					}
					if got.MessageID != "om_message" || got.UserID != "ou_user" || got.ChatID != "oc_group" || got.ChatType != im.ChatTypeGroup || got.Platform != RegionFeishu.Platform {
						t.Fatalf("unexpected message metadata: %+v", got)
					}
				})
			}
		})
	}
}

func TestPostHyperlinksPreserveDestination(t *testing.T) {
	for _, tc := range []struct{ text, href, want string }{
		{"这个视频", "https://youtu.be/abcdefghijk", "这个视频 (https://youtu.be/abcdefghijk)"},
		{"", "https://youtu.be/abcdefghijk", "https://youtu.be/abcdefghijk"},
		{"https://youtu.be/abcdefghijk", "https://youtu.be/abcdefghijk", "https://youtu.be/abcdefghijk"},
	} {
		raw, _ := json.Marshal(map[string]interface{}{"content": [][]map[string]string{{{"tag": "a", "text": tc.text, "href": tc.href}}}})
		content := string(raw)
		ws := convertPostEvent(RegionFeishu, &larkim.EventMessage{Content: &content}, "user", "chat", im.ChatTypeDirect, "message", "")
		encoded, _ := json.Marshal(content)
		body := `{"header":{"event_type":"im.message.receive_v1"},"event":{"sender":{"sender_id":{"open_id":"user"}},"message":{"message_type":"post","message_id":"message","chat_type":"p2p","chat_id":"chat","content":` + string(encoded) + `}}}`
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest("POST", "/", strings.NewReader(body))
		hook, err := (&Adapter{region: RegionFeishu}).ParseCallback(ctx)
		if err != nil || ws == nil || hook == nil || ws.Content != tc.want || hook.Content != tc.want {
			t.Fatalf("ws=%+v hook=%+v err=%v want=%s", ws, hook, err, tc.want)
		}
	}
}
