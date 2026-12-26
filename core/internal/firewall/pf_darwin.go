//go:build darwin

/* SPDX-License-Identifier: MIT
 *
 * Mistgate's macOS kill switch: the real pfctl runner (see README.md here).
 */

package firewall

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
)

type execPFRunner struct{}

// Run executes /sbin/pfctl with LC_ALL=C, so the messages the guard looks for are in English.
func (execPFRunner) Run(stdin string, args ...string) (string, string, error) {
	cmd := exec.Command("/sbin/pfctl", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func NewPFGuard() *PFGuard { return newPFGuard(execPFRunner{}) }
