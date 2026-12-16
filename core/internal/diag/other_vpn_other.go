//go:build !windows

package diag

import "context"

func DetectOtherVPN(context.Context) (OtherVPN, error) { return OtherVPN{}, nil }
