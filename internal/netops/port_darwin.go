//go:build darwin

package netops

import (
	"errors"
	"fmt"
	"io"
	"os/exec"

	"github.com/bailicode/saber/internal/cli"
)

func collectSockets(_ *cli.GlobalOptions, _ io.Writer) ([]PortEntry, error) {
	cmd := exec.Command("lsof", "-nP", "-iTCP", "-iUDP")
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		// lsof exits with code 1 when zero network files match or non-fatal warnings occur
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			if len(out) == 0 {
				return nil, nil
			}
			return parseLsof(string(out))
		}
		return nil, fmt.Errorf("lsof -nP -iTCP -iUDP: %w", err)
	}
	return parseLsof(string(out))
}
