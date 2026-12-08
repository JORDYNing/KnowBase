//go:build windows

package localsandbox

import (
	"github.com/JORDYNing/KnowBase/internal/localsandbox/core"
	"github.com/JORDYNing/KnowBase/internal/localsandbox/winhost"
)

func NewBackend() (core.Backend, error) { return winhost.New() }
