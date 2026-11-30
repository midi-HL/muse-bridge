package core

import (
	"context"
	"github.com/midi-HL/muse-bridge/internal/pool"
	"testing"
)

func TestParseBrowserCookieJSONAsSingleMuseAccount(t *testing.T) {
	text := "[{\"domain\":\".muse.ai\",\"expirationDate\":1796465175.9,\"hostOnly\":false,\"httpOnly\":true,\"name\":\"ps_n\",\"path\":\"/\",\"secure\":true,\"value\":\"synthetic-analytics\"},{\"domain\":\".muse.ai\",\"expirationDate\":1796465175.9,\"hostOnly\":false,\"httpOnly\":true,\"name\":\"hatch_sess\",\"path\":\"/\",\"secure\":true,\"value\":\"synthetic-session\"},{\"domain\":\".muse.ai\",\"expirationDate\":1796465175.9,\"hostOnly\":false,\"httpOnly\":true,\"name\":\"hatch_vml\",\"path\":\"/\",\"secure\":true,\"value\":\"synthetic-vml\"},{\"domain\":\"example.com\",\"name\":\"hatch_gw\",\"value\":\"synthetic-foreign\"}]"
	imports, err := parseAccountImports(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 {
		t.Fatalf("browser cookie array produced %d accounts, want exactly one", len(imports))
	}
	want := map[string]string{"hatch_sess": "synthetic-session", "hatch_vml": "synthetic-vml"}
	if len(imports[0].Cookies) != len(want) {
		t.Fatalf("imported cookie names=%v, want only supported Muse auth cookies", imports[0].Cookies)
	}
	for name, value := range want {
		if imports[0].Cookies[name] != value {
			t.Errorf("cookie %q was not retained", name)
		}
	}
}

func TestParseBrowserCookieJSONRequiresMuseSessionCookie(t *testing.T) {
	for name, text := range map[string]string{
		"missing session": "[{\"domain\":\".muse.ai\",\"name\":\"hatch_vml\",\"value\":\"synthetic-vml\"}]",
		"wrong domain":    "[{\"domain\":\"example.com\",\"name\":\"hatch_sess\",\"value\":\"synthetic-session\"}]",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseAccountImports(text); err == nil {
				t.Fatal("invalid cookie export was accepted")
			}
		})
	}
}

func TestParseAccountJSONWithBrowserCookieMetadata(t *testing.T) {
	for name, text := range map[string]string{
		"nested cookies":    "[{\"id\":\"account-with-metadata\",\"name\":\"display-name\",\"domain\":\"muse.ai\",\"value\":\"metadata-only\",\"pool\":\"api\",\"enabled\":false,\"cookies\":{\"hatch_sess\":\"synthetic-session\"}}]",
		"top-level cookies": "[{\"id\":\"account-with-metadata\",\"name\":\"display-name\",\"domain\":\"muse.ai\",\"value\":\"metadata-only\",\"pool\":\"api\",\"enabled\":false,\"hatch_sess\":\"synthetic-session\"}]",
	} {
		t.Run(name, func(t *testing.T) {
			imports, err := parseAccountImports(text)
			if err != nil {
				t.Fatal(err)
			}
			if len(imports) != 1 || imports[0].ID != "account-with-metadata" {
				t.Fatalf("account metadata changed account identity: %#v", imports)
			}
			got := imports[0]
			if got.Cookies["hatch_sess"] != "synthetic-session" || got.Fields["pool"] != "api" || got.Fields["enabled"] != false {
				t.Fatal("account credentials or routing fields were lost")
			}
		})
	}
}

func TestParseBrowserCookieJSONRejectsMalformedLaterEntry(t *testing.T) {
	prefix := "[{\"name\":\"hatch_sess\",\"value\":\"synthetic-session\",\"domain\":\".muse.ai\"},"
	for name, entry := range map[string]string{
		"missing domain":   "{\"name\":\"hatch_vml\",\"value\":\"synthetic-vml\"}",
		"non-string value": "{\"name\":\"hatch_vml\",\"value\":42,\"domain\":\".muse.ai\"}",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseAccountImports(prefix + entry + "]"); err == nil {
				t.Fatal("malformed later cookie was silently accepted")
			}
		})
	}
}

func TestParseBrowserCookieJSONRejectsMixedAccountRows(t *testing.T) {
	cookie := "{\"name\":\"hatch_sess\",\"value\":\"synthetic-session\",\"domain\":\".muse.ai\"}"
	account := "{\"id\":\"account\",\"cookies\":{\"hatch_sess\":\"synthetic-account-session\"}}"
	for name, text := range map[string]string{
		"cookie first":  "[" + cookie + "," + account + "]",
		"account first": "[" + account + "," + cookie + "]",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseAccountImports(text); err == nil {
				t.Fatal("mixed cookie and account array was accepted")
			}
		})
	}
}

func TestDuplicateCookieImportPreservesRoutingMetadata(t *testing.T) {
	s, _ := testService(t)
	ctx := context.Background()
	if err := s.db.Put(ctx, "node", "proxy-node", map[string]any{"id": "proxy-node", "enabled": true}, map[string]string{"url": "http://127.0.0.1:18080"}); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.Add(ctx, pool.Account{ID: "legacy-id", Label: "Original", Enabled: false, Status: "disabled", NodeID: "proxy-node", Pool: "api", Note: "retain me"}, map[string]string{"hatch_sess": "old-cookie"}); err != nil {
		t.Fatal(err)
	}
	text := `{"id":"legacy-id","label":"Refreshed","cookies":{"hatch_sess":"new-cookie"}}`
	if _, err := s.Action(ctx, "accounts.import", map[string]any{"text": text}); err != nil {
		t.Fatal(err)
	}
	got := s.pool.List()[0]
	if got.NodeID != "proxy-node" || got.Pool != "api" || got.Note != "retain me" || got.Enabled || got.Status != "disabled" {
		t.Fatalf("routing metadata lost on cookie refresh: %#v", got)
	}
	var secret map[string]string
	if err := s.db.Secret(ctx, "account", "legacy-id", &secret); err != nil || secret["hatch_sess"] != "new-cookie" {
		t.Fatalf("cookie was not refreshed: %#v %v", secret, err)
	}
}
