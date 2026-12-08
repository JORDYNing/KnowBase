package access

import (
	"context"
	"github.com/JORDYNing/KnowBase/internal/types"
)

// MessageFileLookup loads a session-authorized persisted message.
type MessageFileLookup interface {
	GetMessage(context.Context, string, string) (*types.Message, error)
}
