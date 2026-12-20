//go:build !windows && !linux && !darwin

package localenv

import (
	"context"
	"os"
)

func listListeners(context.Context) ([]Listener, error) { return nil, nil }

func descendants(int) []int { return nil }

func stopPID(int, bool) error { return nil }

func ownPID() int { return os.Getpid() }
