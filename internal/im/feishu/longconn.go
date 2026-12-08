package feishu

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/JORDYNing/KnowBase/internal/im"
	"github.com/JORDYNing/KnowBase/internal/logger"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

// MessageHandler is called when an IM message is received via long connection.
type MessageHandler func(ctx context.Context, msg *im.IncomingMessage) error

// botOpenIDProvider supplies this app's own Feishu/Lark bot open_id. It is
// shared with the webhook path so both delivery modes use the same mention
// matching rule.
type botOpenIDProvider interface {
	BotOpenID(ctx context.Context) (string, error)
}

// LongConnClient manages a Feishu/Lark WebSocket long connection.
type LongConnClient struct {
	region            Region
	appID             string
	wsClient          *larkws.Client
	botOpenIDProvider botOpenIDProvider
}

// NewLongConnClient creates a long connection client on the given region's cloud.
// apiBaseURL overrides the SDK's bootstrap domain (empty uses the region
// default); set it to a reverse-proxy origin for private/internal deployments.
// When a message arrives, it converts it to IncomingMessage and calls handler.
func NewLongConnClient(
	region Region, appID, appSecret, apiBaseURL string,
	botOpenIDProvider botOpenIDProvider, handler MessageHandler,
) *LongConnClient {
	var client *LongConnClient

	// Long connection mode does not require verificationToken or encryptKey;
	// those are only used for webhook signature verification and decryption.
	eventHandler := dispatcher.NewEventDispatcher("", "").
		OnP2MessageReceiveV1(func(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
			botID := ""
			if event != nil && event.Event != nil && event.Event.Message != nil && len(event.Event.Message.Mentions) > 0 {
				botID = client.botOpenID(ctx)
			}
			msg := convertEvent(region, botID, event)
			if msg == nil {
				return nil
			}
			return handler(ctx, msg)
		})

	sdkLogger := &feishuLoggerAdapter{region: region, appID: appID}

	apiBaseURL = strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if apiBaseURL == "" {
		apiBaseURL = region.OpenBaseURL
	}

	// WithDomain points the SDK at the region's cloud (open.feishu.cn by
	// default). apiBaseURL overrides it for deployments that reach Feishu
	// through a reverse proxy.
	wsClient := larkws.NewClient(appID, appSecret,
		larkws.WithEventHandler(eventHandler),
		larkws.WithAutoReconnect(true),
		larkws.WithLogger(sdkLogger),
		larkws.WithDomain(apiBaseURL),
	)

	client = &LongConnClient{
		region:            region,
		appID:             appID,
		wsClient:          wsClient,
		botOpenIDProvider: botOpenIDProvider,
	}
	return client
}

// Start begins the WebSocket long connection. It blocks until ctx is cancelled.
func (c *LongConnClient) Start(ctx context.Context) error {
	logger.Infof(ctx, "[IM] %s WebSocket connecting (app_id=%s)...", c.region.Label, c.appID)
	return c.wsClient.Start(ctx)
}

// botOpenID resolves this app's own bot open_id through the shared provider.
// The service enforces the configured channel mention policy before dispatch.
func (c *LongConnClient) botOpenID(ctx context.Context) string {
	if c.botOpenIDProvider == nil {
		logger.Warnf(ctx, "[%s] bot open_id provider is not configured", c.region.Label)
		return ""
	}
	openID, err := c.botOpenIDProvider.BotOpenID(ctx)
	if err != nil {
		logger.Warnf(ctx, "[%s] failed to resolve bot open_id: %v", c.region.Label, err)
		return ""
	}
	return openID
}

// Close tears down the WebSocket long connection.
//
// This is the only reliable way to stop a long connection: the SDK's
// Start blocks on a bare select{} and neither Start, pingLoop, nor
// receiveMessageLoop observe the passed context, so cancelling ctx alone leaves
// the underlying socket alive and the SDK auto-reconnecting. Client.Close()
// (added in oapi-sdk-go v3.9.7) flips autoReconnect off and calls disconnect,
// which actually closes the socket. Callers should still cancel the start ctx
// as a belt-and-braces fallback for the start goroutine.
func (c *LongConnClient) Close() {
	c.wsClient.Close()
}

// feishuLoggerAdapter bridges the Feishu/Lark SDK logger to our unified logger,
// replacing raw SDK connection messages with a consistent format.
type feishuLoggerAdapter struct {
	region Region
	appID  string
}

func (l *feishuLoggerAdapter) Debug(ctx context.Context, args ...interface{}) {
	logger.Debugf(ctx, "[%s] %s", l.region.Label, fmt.Sprint(args...))
}

func (l *feishuLoggerAdapter) Info(ctx context.Context, args ...interface{}) {
	msg := fmt.Sprint(args...)
	if strings.HasPrefix(msg, "connected to ") {
		logger.Infof(ctx, "[IM] %s WebSocket connected successfully (app_id=%s)", l.region.Label, l.appID)
		return
	}
	logger.Infof(ctx, "[%s] %s", l.region.Label, msg)
}

func (l *feishuLoggerAdapter) Warn(ctx context.Context, args ...interface{}) {
	logger.Warnf(ctx, "[%s] %s", l.region.Label, fmt.Sprint(args...))
}

func (l *feishuLoggerAdapter) Error(ctx context.Context, args ...interface{}) {
	logger.Errorf(ctx, "[%s] %s", l.region.Label, fmt.Sprint(args...))
}

// convertEvent converts a Feishu/Lark SDK event to a unified IncomingMessage.
// Supports text, file, image and post messages. Returns nil for other types.
func convertEvent(region Region, botOpenID string, event *larkim.P2MessageReceiveV1) (incoming *im.IncomingMessage) {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		logger.Warnf(context.Background(), "[%s][RX] event dropped: nil event/event/message", region.Label)
		return nil
	}

	msg := event.Event.Message
	defer func() {
		if incoming != nil {
			incoming.ThreadID = cmp.Or(ptrStr(msg.RootId), incoming.MessageID)
			for _, mention := range msg.Mentions {
				if mention != nil && mention.Id != nil && mention.Id.OpenId != nil {
					incoming.MentionedUserIDs = append(incoming.MentionedUserIDs, *mention.Id.OpenId)
				}
			}
		}
	}()

	// Debug: log every raw receive event so we can see exactly what the platform
	// delivers (or doesn't). This is the single chokepoint for all message
	// types — adding it here catches text/file/image/post uniformly.
	logger.Infof(context.Background(),
		"[%s][RX] msg_type=%q chat_type=%q chat_id=%q msg_id=%q root_id=%q parent_id=%q "+
			"thread_id=%q content=%q mentions=%v",
		region.Label,
		ptrStr(msg.MessageType), ptrStr(msg.ChatType), ptrStr(msg.ChatId),
		ptrStr(msg.MessageId), ptrStr(msg.RootId), ptrStr(msg.ParentId),
		ptrStr(msg.ThreadId), ptrStr(msg.Content), describeMentions(msg.Mentions),
	)

	if msg.MessageType == nil {
		return nil
	}

	msgType := *msg.MessageType

	// Sender info
	openID := ""
	if event.Event.Sender != nil && event.Event.Sender.SenderId != nil && event.Event.Sender.SenderId.OpenId != nil {
		openID = *event.Event.Sender.SenderId.OpenId
	}

	// Chat type
	chatType := im.ChatTypeDirect
	chatID := ""
	if msg.ChatType != nil && *msg.ChatType == "group" {
		chatType = im.ChatTypeGroup
		if msg.ChatId != nil {
			chatID = *msg.ChatId
		}
	}

	// Message ID
	messageID := ""
	if msg.MessageId != nil {
		messageID = *msg.MessageId
	}

	switch msgType {
	case "text":
		return convertTextEvent(region, msg, openID, chatID, chatType, messageID, botOpenID)
	case "file":
		return convertFileEvent(region, msg, openID, chatID, chatType, messageID)
	case "image":
		return convertImageEvent(region, msg, openID, chatID, chatType, messageID)
	case "post":
		return convertPostEvent(region, msg, openID, chatID, chatType, messageID, botOpenID)
	default:
		return nil
	}
}

// describeMentions renders mention metadata compactly for receive logs.
func describeMentions(mentions []*larkim.MentionEvent) []string {
	out := make([]string, 0, len(mentions))
	for _, mention := range mentions {
		if mention == nil {
			continue
		}
		key := ptrStr(mention.Key)
		mentionedType := ptrStr(mention.MentionedType)
		name := ptrStr(mention.Name)
		openID := ""
		if mention.Id != nil && mention.Id.OpenId != nil {
			openID = *mention.Id.OpenId
		}
		out = append(out, fmt.Sprintf("key=%s type=%s name=%s open_id=%s", key, mentionedType, name, openID))
	}
	return out
}

// convertTextEvent handles text message type.
func convertTextEvent(
	region Region, msg *larkim.EventMessage,
	openID, chatID string, chatType im.ChatType, messageID, botOpenID string,
) *im.IncomingMessage {
	var textContent struct {
		Text string `json:"text"`
	}
	if msg.Content == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(*msg.Content), &textContent); err != nil {
		return nil
	}

	content := renderTextMentions(textContent.Text, msg.Mentions, botOpenID, chatType)

	return &im.IncomingMessage{
		Platform:    region.Platform,
		MessageType: im.MessageTypeText,
		UserID:      openID,
		ChatID:      chatID,
		ChatType:    chatType,
		Content:     strings.TrimSpace(content),
		MessageID:   messageID,
	}
}

// convertFileEvent handles file message type.
func convertFileEvent(
	region Region, msg *larkim.EventMessage,
	openID, chatID string, chatType im.ChatType, messageID string,
) *im.IncomingMessage {
	if msg.Content == nil {
		return nil
	}
	var fileContent struct {
		FileKey  string `json:"file_key"`
		FileName string `json:"file_name"`
	}
	if err := json.Unmarshal([]byte(*msg.Content), &fileContent); err != nil {
		return nil
	}
	if fileContent.FileKey == "" {
		return nil
	}

	return &im.IncomingMessage{
		Platform:    region.Platform,
		MessageType: im.MessageTypeFile,
		UserID:      openID,
		ChatID:      chatID,
		ChatType:    chatType,
		MessageID:   messageID,
		FileKey:     fileContent.FileKey,
		FileName:    fileContent.FileName,
	}
}

// convertImageEvent handles image message type.
// Downloads via GetMessageResource API with type=image.
func convertImageEvent(
	region Region, msg *larkim.EventMessage,
	openID, chatID string, chatType im.ChatType, messageID string,
) *im.IncomingMessage {
	if msg.Content == nil {
		return nil
	}
	var imageContent struct {
		ImageKey string `json:"image_key"`
	}
	if err := json.Unmarshal([]byte(*msg.Content), &imageContent); err != nil {
		return nil
	}
	if imageContent.ImageKey == "" {
		return nil
	}

	return &im.IncomingMessage{
		Platform:    region.Platform,
		MessageType: im.MessageTypeImage,
		UserID:      openID,
		ChatID:      chatID,
		ChatType:    chatType,
		MessageID:   messageID,
		FileKey:     imageContent.ImageKey,
		FileName:    imageContent.ImageKey + ".png",
	}
}

// convertPostEvent handles rich-text (post) message type.
// Extracts plain text and the first attachment for the attachment pipeline.
func convertPostEvent(
	region Region, msg *larkim.EventMessage,
	openID, chatID string, chatType im.ChatType, messageID, botOpenID string,
) *im.IncomingMessage {
	if msg.Content == nil {
		return nil
	}

	result, _ := parsePostContent(region, *msg.Content, openID, chatID, chatType, messageID, msg.Mentions, botOpenID)
	return result
}

func parsePostContent(region Region, rawContent, openID, chatID string, chatType im.ChatType, messageID string, mentions []*larkim.MentionEvent, botOpenID string) (*im.IncomingMessage, error) {
	type post struct {
		Title   string              `json:"title"`
		Content [][]json.RawMessage `json:"content"`
		Files   []struct {
			FileKey  string `json:"file_key"`
			FileName string `json:"file_name"`
			IsFolder bool   `json:"is_folder"`
		} `json:"files"`
	}
	var postContent post
	if err := json.Unmarshal([]byte(rawContent), &postContent); err != nil {
		return nil, fmt.Errorf("unmarshal post content: %w", err)
	}
	if postContent.Content == nil && postContent.Files == nil {
		var localized map[string]json.RawMessage
		if err := json.Unmarshal([]byte(rawContent), &localized); err != nil {
			return nil, err
		}
		for _, locale := range []string{"zh_cn", "en_us", "ja_jp"} {
			if localized[locale] != nil {
				if err := json.Unmarshal(localized[locale], &postContent); err != nil {
					return nil, fmt.Errorf("unmarshal localized post content: %w", err)
				}
				break
			}
		}
	}

	var textParts []string
	imageKey := ""
	if postContent.Title != "" {
		textParts = append(textParts, postContent.Title)
	}

	for _, line := range postContent.Content {
		var lineText strings.Builder
		for _, elem := range line {
			var tag struct {
				Tag      string `json:"tag"`
				Text     string `json:"text"`
				Href     string `json:"href"`
				ImageKey string `json:"image_key"`
				UserID   string `json:"user_id"`
			}
			if err := json.Unmarshal(elem, &tag); err != nil {
				continue
			}
			switch tag.Tag {
			case "text":
				lineText.WriteString(tag.Text)
			case "a":
				lineText.WriteString(tag.Text)
				if href := strings.TrimSpace(tag.Href); href != "" && href != strings.TrimSpace(tag.Text) {
					if strings.TrimSpace(tag.Text) != "" {
						lineText.WriteString(" (" + href + ")")
					} else {
						lineText.WriteString(href)
					}
				}
			case "img":
				if imageKey == "" {
					imageKey = tag.ImageKey
				}
			case "at":
				lineText.WriteString(renderPostMention(tag.UserID, mentions, botOpenID, chatType))
			}
		}
		if t := strings.TrimSpace(lineText.String()); t != "" {
			textParts = append(textParts, t)
		}
	}

	content := renderTextMentions(strings.Join(textParts, "\n"), mentions, botOpenID, chatType)

	content = strings.TrimSpace(content)
	messageType := im.MessageTypeText
	fileKey, fileName := imageKey, ""
	if imageKey != "" {
		messageType = im.MessageTypeImage
		fileName = imageKey + ".png"
	}
	// IncomingMessage carries one attachment, so use the first non-folder file.
	for _, file := range postContent.Files {
		if !file.IsFolder && file.FileKey != "" {
			messageType = im.MessageTypeFile
			fileKey, fileName = file.FileKey, file.FileName
			break
		}
	}
	if content == "" && fileKey == "" {
		return nil, nil
	}

	return &im.IncomingMessage{
		Platform:    region.Platform,
		MessageType: messageType,
		UserID:      openID,
		ChatID:      chatID,
		ChatType:    chatType,
		Content:     content,
		MessageID:   messageID,
		FileKey:     fileKey,
		FileName:    fileName,
	}, nil
}

// ptrStr safely dereferences a *string for logging; returns "" for nil so the
// log line stays readable instead of printing <nil>.
func ptrStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
