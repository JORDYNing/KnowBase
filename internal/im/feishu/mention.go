package feishu

import (
	"context"
	"slices"

	"github.com/JORDYNing/KnowBase/internal/im"
)

// IsBotMentioned matches event mention IDs against this application's bot.
func (a *Adapter) IsBotMentioned(ctx context.Context, msg *im.IncomingMessage) (bool, error) {
	if len(msg.MentionedUserIDs) == 0 {
		return false, nil
	}
	openID, err := a.BotOpenID(ctx)
	if err != nil {
		return false, err
	}
	return slices.Contains(msg.MentionedUserIDs, openID), nil
}
