package config

import "strings"

// ConsoleURL reads CUSTOMER_CONSOLE_URL, the customer console's origin
// (https outside development and test), which alert emails link into.
func ConsoleURL(getenv func(string) string, env Env) (string, error) {
	u, err := absoluteURL("CUSTOMER_CONSOLE_URL", getenv("CUSTOMER_CONSOLE_URL"), env)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(u.String(), "/"), nil
}
