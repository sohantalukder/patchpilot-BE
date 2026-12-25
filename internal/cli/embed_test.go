package cli

import "testing"

// The CLI refuses delivery URLs the SDK would refuse on the device.
func TestCheckDeliveryURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://updates.example.com":     true,
		"https://updates.example.com/":    true,
		"http://127.0.0.1:8082":           true,
		"http://localhost:8082":           true,
		"http://updates.example.com":      false,
		"http://127.0.0.2:8082":           false,
		"https://u@updates.example.com":   false,
		"https://updates.example.com/v1":  false,
		"https://updates.example.com?a=1": false,
		"ftp://updates.example.com":       false,
		"updates.example.com":             false,
	} {
		if err := checkDeliveryURL(raw); (err == nil) != ok {
			t.Errorf("checkDeliveryURL(%q) = %v, want ok=%v", raw, err, ok)
		}
	}
}
