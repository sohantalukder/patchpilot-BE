package delivery

import "regexp"

// Patterns from api/delivery.v1.yaml.
var (
	channelPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)
	installationPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
)
