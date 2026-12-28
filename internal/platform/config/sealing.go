package config

import (
	"fmt"
	"strings"
)

// previousKeyErr checks a <name>_PREVIOUS sealing key: it needs a current key,
// must differ from it, and follows the same length and local-value rules.
func previousKeyErr(name, key, previous string, env Env) error {
	switch {
	case previous == "":
		return nil
	case key == "":
		return fmt.Errorf("%s_PREVIOUS needs %s", name, name)
	case previous == key:
		return fmt.Errorf("%s_PREVIOUS must differ from %s", name, name)
	case len(previous) < 32:
		return fmt.Errorf("%s_PREVIOUS must be at least 32 characters", name)
	case !env.LocalOnly() && strings.Contains(previous, localPasswordMarker):
		return fmt.Errorf("%s_PREVIOUS is a local development value", name)
	}
	return nil
}
