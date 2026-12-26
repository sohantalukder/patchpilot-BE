package appstore

import "time"

// TokenForTest signs a token as if the time were now.
func TokenForTest(c *Client, now time.Time) (string, error) {
	c.now = func() time.Time { return now }
	return c.token()
}

// Must panics on err, for test setup.
func Must(c *Client, err error) *Client {
	if err != nil {
		panic(err)
	}
	return c
}
