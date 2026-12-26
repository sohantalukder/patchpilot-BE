package delivery

import "regexp"

// Patterns from api/delivery.v1.yaml.
var (
	channelPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)
	installationPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
	versionPattern      = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
	osVersionPattern    = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3})?$`)
	sdkVersionPattern   = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}(-[0-9A-Za-z.]{1,20})?$`)
)
