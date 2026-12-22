//go:build websites

package institution

import "testing"

// Run explicitly when checking a directory change from an internet-connected
// installation. Ordinary tests and CI never contact financial institutions.
func TestPublicBankWebsites(t *testing.T) {
	client := NewClient()
	for _, id := range []string{"chase", "wells-fargo", "bank-of-america", "us-1stbankofseaislecity"} {
		t.Run(id, func(t *testing.T) {
			icon, err := client.Fetch(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("received %d bytes of %s", len(icon.Data), icon.Type)
		})
	}
}
