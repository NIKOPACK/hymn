package api_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/acl"
	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
)

func TestPropertyBugBallSDKIsSensitiveInputMasksOTPAndPrivate(t *testing.T) {
	t.Parallel()

	sealer, err := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	if err != nil {
		t.Fatalf("NewAESGCMSealer err = %v", err)
	}
	repo := newFakeRepo()
	srv := api.NewServer(api.ServerOptions{
		Domain:           "hymn.test",
		Version:          "0.3.0",
		Repo:             repo,
		ACLEngine:        acl.NewEngine(repo),
		Sealer:           sealer,
		RegistrationMode: config.RegistrationOpen,
		Now:              func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) },
	})
	handler := api.NewHTTPHandler(srv)

	reg := doJSONRequest(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "sdk-prop@hymn.test", "displayName": "Alice", "password": "password123",
	})
	cookie := sessionCookieFromRec(t, reg)
	teamRec := doJSONRequest(t, handler, http.MethodPost, "/api/v1/teams", map[string]string{
		"name": "SDK Prop", "gitProvider": "github", "modelAuthMode": "byos",
	}, cookie)
	var team api.Team
	_ = json.NewDecoder(teamRec.Body).Decode(&team)
	teamID := team.Id.String()

	for _, capKey := range []string{"bug_floating_ball", "rrweb_replay"} {
		if rec := doJSONRequest(t, handler, http.MethodPatch, "/api/v1/teams/"+teamID+"/capabilities/"+capKey, map[string]bool{"enabled": true}, cookie); rec.Code != http.StatusOK {
			t.Fatalf("enable %s = %d: %s", capKey, rec.Code, rec.Body.String())
		}
	}

	sdkRec := doJSONRequest(t, handler, http.MethodGet, "/api/v1/bug-ball/sdk.js?teamId="+teamID+"&slug=app", nil)
	if sdkRec.Code != http.StatusOK {
		t.Fatalf("GET sdk.js = %d", sdkRec.Code)
	}
	sdkSrc := sdkRec.Body.String()
	const fnStart = "  function isSensitiveInput(el) {"
	const fnEnd = "\n  function recordSnapshot()"
	sIdx := strings.Index(sdkSrc, fnStart)
	eIdx := strings.Index(sdkSrc, fnEnd)
	if sIdx < 0 || eIdx <= sIdx {
		t.Fatalf("failed to extract isSensitiveInput from SDK output")
	}
	fnCode := sdkSrc[sIdx:eIdx]

	const seed uint64 = 0x5d410010
	rng := rand.New(rand.NewPCG(seed, seed^0x8888))
	sensitiveHints := []string{"otp", "totp", "2fa", "verification-code", "verification_code", "password", "token", "secret", "api_key"}
	sensitiveAutocompletes := []string{"one-time-code", "cc-number", "current-password", "new-password"}
	benignNames := []string{"title", "summary", "branchName", "description", "searchQuery", "commitMessage"}

	type probeCase struct {
		Type         string `json:"type"`
		PrivateAttr  bool   `json:"privateAttr"`
		ClosestPriv  bool   `json:"closestPriv"`
		Autocomplete string `json:"autocomplete"`
		Name         string `json:"name"`
		ID           string `json:"id"`
		AriaLabel    string `json:"ariaLabel"`
		Want         bool   `json:"want"`
	}

	cases := make([]probeCase, 0, 100)
	for trial := range 100 {
		if trial%2 == 0 {
			c := probeCase{Type: "text", Want: true}
			switch rng.IntN(5) {
			case 0:
				c.Type = "password"
			case 1:
				c.PrivateAttr = true
			case 2:
				c.ClosestPriv = true
			case 3:
				c.Autocomplete = sensitiveAutocompletes[rng.IntN(len(sensitiveAutocompletes))]
			case 4:
				h := sensitiveHints[rng.IntN(len(sensitiveHints))]
				switch rng.IntN(3) {
				case 0:
					c.Name = fmt.Sprintf("user_%s_%d", h, trial)
				case 1:
					c.ID = fmt.Sprintf("field-%s-%d", h, trial)
				default:
					c.AriaLabel = fmt.Sprintf("Enter %s", h)
				}
			}
			cases = append(cases, c)
		} else {
			b := benignNames[rng.IntN(len(benignNames))]
			cases = append(cases, probeCase{
				Type:         "text",
				Autocomplete: "off",
				Name:         fmt.Sprintf("%s_%d", b, trial),
				ID:           fmt.Sprintf("input_%s_%d", b, trial),
				AriaLabel:    fmt.Sprintf("Input %s", b),
				Want:         false,
			})
		}
	}

	casesJSON, _ := json.Marshal(cases)
	runner := fmt.Sprintf(`%s
const cases = %s;
for (let i = 0; i < cases.length; i++) {
  const c = cases[i];
  const el = {
    type: c.type,
    name: c.name,
    id: c.id,
    hasAttribute: (k) => k === "data-hymn-private" && c.privateAttr,
    closest: (sel) => sel === "[data-hymn-private]" && c.closestPriv ? {} : null,
    getAttribute: (k) => k === "autocomplete" ? c.autocomplete : (k === "aria-label" ? c.ariaLabel : ""),
  };
  const got = isSensitiveInput(el);
  if (got !== c.want) {
    console.error("mismatch at trial", i, "case=", c, "got=", got);
    process.exit(1);
  }
}
`, fnCode, string(casesJSON))

	cmd := exec.Command("node", "-e", runner)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node SDK property verification failed: %v\n%s", err, string(out))
	}
}
