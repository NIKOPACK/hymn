package replay_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/replay"
)

func TestSanitizeAndValidateEmptyAndInvalid(t *testing.T) {
	t.Parallel()

	for _, empty := range []string{"", "   ", "[]", " [ ] ", "[\n\t ]"} {
		if !replay.IsEmptyReplayPayload(empty) {
			t.Fatalf("IsEmptyReplayPayload(%q) = false, want true", empty)
		}
		res, err := replay.SanitizeAndValidate(empty)
		if err != nil {
			t.Fatalf("SanitizeAndValidate(%q) err = %v", empty, err)
		}
		if res.EventsJSON != "[]" || res.DurationMs != 0 || res.EventCount != 0 || res.RedactedCount != 0 {
			t.Fatalf("SanitizeAndValidate(%q) = %+v", empty, res)
		}
	}
	for _, nonEmpty := range []string{`[{"type":"click","timestamp":1000}]`, `{}`, `[null]`, `[] trailing`} {
		if replay.IsEmptyReplayPayload(nonEmpty) {
			t.Fatalf("IsEmptyReplayPayload(%q) = true, want false", nonEmpty)
		}
	}

	invalidCases := []string{
		`{"type":"click","timestamp":1}`,
		`null`,
		`[123]`,
		`[{"type":"click","timestamp":NaN}]`,
		`[{"type":"click","timestamp":Infinity}]`,
		`[{"type":"click","timestamp":-5}]`,
		`[{"type":"click"}]`,
		`[{"timestamp":10}]`,
		`[{"type":9,"timestamp":10}]`,
		`[{"type":1.5,"timestamp":10}]`,
		`[{"type":"evil_script","timestamp":10}]`,
		`[{"type":"click","timestamp":10}] trailing`,
	}
	for _, raw := range invalidCases {
		if _, err := replay.SanitizeAndValidate(raw); !errors.Is(err, replay.ErrInvalidReplay) {
			t.Fatalf("SanitizeAndValidate(%q) err = %v, want ErrInvalidReplay", raw, err)
		}
	}

	oversized := "[" + strings.Repeat(`{"type":"click","timestamp":1000,"target":"btn"},`, 14000) + `{"type":"click","timestamp":1000}]`
	if _, err := replay.SanitizeAndValidate(oversized); !errors.Is(err, replay.ErrReplayTooLarge) {
		t.Fatalf("oversized err = %v, want ErrReplayTooLarge", err)
	}
}

func TestSanitizeAndValidateWindowSortAndCap(t *testing.T) {
	t.Parallel()

	// Unsorted events spanning > 60s: 1000ms should be dropped when maxTs is 70000ms.
	raw := `[
		{"type":"click","timestamp":70000,"target":"#submit"},
		{"type":"snapshot","timestamp":1000,"url":"/old"},
		{"type":"navigation","timestamp":12000,"url":"/checkout"},
		{"type":2,"timestamp":10000,"data":{"url":"/cart"}}
	]`
	res, err := replay.SanitizeAndValidate(raw)
	if err != nil {
		t.Fatalf("SanitizeAndValidate err = %v", err)
	}
	if res.EventCount != 3 {
		t.Fatalf("EventCount = %d, want 3 (1000ms event outside 60s window)", res.EventCount)
	}
	if res.DurationMs != 60000 {
		t.Fatalf("DurationMs = %d, want 60000 (70000 - 10000)", res.DurationMs)
	}

	var parsed []map[string]any
	if err := json.Unmarshal([]byte(res.EventsJSON), &parsed); err != nil {
		t.Fatalf("unmarshal sanitized json: %v", err)
	}
	if len(parsed) != 3 || parsed[0]["timestamp"] != float64(10000) || parsed[2]["timestamp"] != float64(70000) {
		t.Fatalf("events not sorted ascending: %+v", parsed)
	}

	// Cap at 500 events keeping the most recent 500.
	var items []string
	for i := range 550 {
		items = append(items, fmt.Sprintf(`{"type":"click","timestamp":%d,"seq":%d}`, 1000+i*10, i))
	}
	res550, err := replay.SanitizeAndValidate("[" + strings.Join(items, ",") + "]")
	if err != nil {
		t.Fatalf("550 events err = %v", err)
	}
	if res550.EventCount != replay.MaxReplayEvents {
		t.Fatalf("EventCount = %d, want %d", res550.EventCount, replay.MaxReplayEvents)
	}
	var parsed550 []map[string]any
	_ = json.Unmarshal([]byte(res550.EventsJSON), &parsed550)
	if parsed550[0]["seq"] != float64(50) || parsed550[499]["seq"] != float64(549) {
		t.Fatalf("expected newest 500 events (50..549), got first=%v last=%v", parsed550[0]["seq"], parsed550[499]["seq"])
	}
}

func TestSanitizeAndValidateDeepSecretAndPIIRedaction(t *testing.T) {
	t.Parallel()

	raw := `[
		{
			"type": "snapshot",
			"timestamp": 1000,
			"url": "https://alice:topsecretpass@preview.hymn.dev/pay?token=tok_abc123&tab=billing",
			"headers": {
				"Authorization": "Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
				"x-api-key": "my-secret-header",
				"Cookie": "hymn_session=secretcookie"
			}
		},
		{
			"type": "input",
			"timestamp": 2000,
			"inputType": "password",
			"target": "#pwd",
			"value": "MySuperPassword99!"
		},
		{
			"type": 3,
			"timestamp": 2500,
			"data": {
				"attributes": {"type": "password"},
				"text": "HiddenPasswordInput"
			}
		},
		{
			"type": "console",
			"timestamp": 3000,
			"level": "error",
			"message": "Failed with sk-ant-secret12345678 ghp_abcdefghijklmnop AKIAIOSFODNN7EXAMPLE postgres://dbuser:dbpass@db.internal:5432/prod DATABASE_URL=postgres://u:p@host/db OPENAI_API_KEY=sk-1234567890abcdef -----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----"
		}
	]`

	res, err := replay.SanitizeAndValidate(raw)
	if err != nil {
		t.Fatalf("SanitizeAndValidate err = %v", err)
	}
	if res.RedactedCount < 8 {
		t.Fatalf("RedactedCount = %d, want >= 8", res.RedactedCount)
	}

	forbidden := []string{
		"topsecretpass",
		"tok_abc123",
		"eyJhbGciOiJIUzI1NiJ9",
		"my-secret-header",
		"secretcookie",
		"MySuperPassword99!",
		"HiddenPasswordInput",
		"sk-ant-secret12345678",
		"ghp_abcdefghijklmnop",
		"AKIAIOSFODNN7EXAMPLE",
		"dbuser:dbpass",
		"sk-1234567890abcdef",
		"MIIEowIBAAKCAQEA",
	}
	for _, secret := range forbidden {
		if strings.Contains(res.EventsJSON, secret) {
			t.Fatalf("sanitized replay leaked %q: %s", secret, res.EventsJSON)
		}
	}
	if !strings.Contains(res.EventsJSON, "tab=billing") {
		t.Fatalf("non-sensitive query parameter tab=billing should be preserved: %s", res.EventsJSON)
	}
	if !strings.Contains(res.EventsJSON, replay.RedactedMarker) {
		t.Fatalf("expected %s marker in sanitized output", replay.RedactedMarker)
	}
}

func TestScrubJSONArraySecretsTimelineAndPrompt(t *testing.T) {
	t.Parallel()

	scrubbedNet, err := replay.ScrubJSONArraySecrets(`[{"url":"https://api.example.com/v1/pay?api_key=secret123&ok=1","status":500,"headers":{"authorization":"Bearer abcdef123456"}}]`)
	if err != nil {
		t.Fatalf("ScrubJSONArraySecrets err = %v", err)
	}
	if strings.Contains(scrubbedNet, "secret123") || strings.Contains(scrubbedNet, "abcdef123456") {
		t.Fatalf("ScrubJSONArraySecrets leaked secrets: %s", scrubbedNet)
	}
	if !strings.Contains(scrubbedNet, "ok=1") {
		t.Fatalf("expected non-secret query param preserved: %s", scrubbedNet)
	}

	eventsJSON := `[
		{"type":"snapshot","timestamp":10000,"url":"/checkout","viewport":"390x844"},
		{"type":"click","timestamp":22400,"target":"button#pay","x":180,"y":620},
		{"type":"network","timestamp":22800,"method":"POST","url":"/api/orders?token=secretval","status":500},
		{"type":"console","timestamp":22900,"level":"error","message":"Checkout failed Bearer tok_12345678"}
	]`
	res, err := replay.SanitizeAndValidate(eventsJSON)
	if err != nil {
		t.Fatalf("SanitizeAndValidate err = %v", err)
	}
	summary := replay.BuildTimelineSummary(res.EventsJSON, 25)
	if !strings.Contains(summary, "[+0.0s] snapshot /checkout") ||
		!strings.Contains(summary, "[+12.4s] click button#pay @(180,620)") ||
		!strings.Contains(summary, "[+12.8s] network POST /api/orders?token=[REDACTED] -> 500") ||
		strings.Contains(summary, "secretval") ||
		strings.Contains(summary, "tok_12345678") {
		t.Fatalf("unexpected timeline summary:\n%s", summary)
	}

	prompt := replay.BuildAIFixPrompt(replay.AIFixPromptInput{
		BugSeqNumber:      42,
		Title:             "Pay CTA returns 500",
		Description:       "Fails with Bearer tok_999999",
		ReproSteps:        "Click Pay",
		BranchName:        "arena/checkout",
		CommitSHA:         "deadbeef",
		PreviewURL:        "https://arena.preview.hymn.dev/checkout?secret=hidden",
		Viewport:          "390x844",
		HarnessType:       "claude_code",
		HasScreenshot:     true,
		ReplayDurationMs:  res.DurationMs,
		ReplayEventCount:  res.EventCount,
		ReplaySummary:     summary,
		ConsoleErrorsJSON: `[{"message":"TypeError with sk-1234567890abcdef"}]`,
		NetworkErrorsJSON: `[{"url":"https://api.example.com/pay?token=abc123","status":500}]`,
		Instructions:      "Preserve existing checkout telemetry",
	})
	if strings.Contains(prompt, "tok_999999") || strings.Contains(prompt, "hidden") || strings.Contains(prompt, "sk-1234567890abcdef") || strings.Contains(prompt, "abc123") || strings.Contains(prompt, "data:image/") {
		t.Fatalf("prompt leaked secret or raw image data:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Screenshot Attached: true") || !strings.Contains(prompt, "Preserve existing checkout telemetry") {
		t.Fatalf("prompt missing expected sections:\n%s", prompt)
	}
}

func TestSanitizeAndValidateBypassVectors(t *testing.T) {
	t.Parallel()

	raw := `[
		{
			"type": 2,
			"timestamp": 1000,
			"data": {
				"node": {
					"type": 2,
					"tagName": "div",
					"Attributes": {
						"DATA-HYMN-PRIVATE": "",
						"value": "AttrSecretValue"
					},
					"childNodes": [
						{"type": 3, "textContent": "PrivateSubtreeText"},
						{
							"type": 2,
							"tagName": "span",
							"children": [
								{"type": 3, "text": "DeepNestedPrivateText"}
							]
						}
					]
				}
			}
		},
		{
			"type": 3,
			"timestamp": 1500,
			"data": {
				"source": 0,
				"adds": [
					{
						"parentId": 1,
						"node": {
							"type": 2,
							"tagName": "input",
							"attributes": {
								"AutoComplete": "current-password",
								"value": "CurrentPass123!"
							}
						}
					},
					{
						"parentId": 1,
						"node": {
							"type": 2,
							"tagName": "input",
							"attributes": {
								"autocomplete": "new-password",
								"value": "NewPass456!"
							}
						}
					}
				],
				"texts": [
					{"id": 9, "value": "VisibleTextMutation"}
				]
			}
		},
		{
			"type": 3,
			"timestamp": 1600,
			"data-hymn-private": true,
			"payload": {
				"texts": [
					{"id": 11, "value": "DirectPrivateTextsSecret"}
				]
			}
		},
		{
			"type": "network",
			"timestamp": 2000,
			"method": "POST",
			"url": "https://my_secret_token@auth.example.com/cb#access_token=oauth_acc_1&id_token=oidc_id_2&state=keepstate",
			"safeEmailUrl": "https://example.com?email=alice@example.com",
			"headerTuples": [
				["x-api-key", "TupleSecretApiKey"],
				["Accept", "application/json"]
			],
			"headerObjects": [
				{"Name": "Authorization", "Value": "ObjSecretAuth"},
				{"key": "xApiKey", "value": "ObjSecretXApiKey"},
				{"HEADER": "Cookie", "value": "ObjSecretCookie"},
				{"name": "Content-Type", "value": "application/json"}
			],
			"extra": {
				"xApiKey": "CamelXApiKey",
				"authToken": "CamelAuthToken",
				"clientSecret": "CamelClientSecret",
				"sessionToken": "CamelSessionToken",
				"bearerToken": "CamelBearerToken",
				"idToken": "CamelIdToken",
				"csrfToken": "CamelCsrfToken",
				"APIKey": "AcronymApiKey",
				"isPrivate": false,
				"inputType": "text"
			}
		},
		{
			"type": "input",
			"timestamp": 2500,
			"isPrivate": false,
			"target": "#search",
			"value": "VisibleSearchQuery"
		}
	]`

	res, err := replay.SanitizeAndValidate(raw)
	if err != nil {
		t.Fatalf("SanitizeAndValidate err = %v", err)
	}

	forbidden := []string{
		"AttrSecretValue",
		"PrivateSubtreeText",
		"DeepNestedPrivateText",
		"CurrentPass123!",
		"NewPass456!",
		"DirectPrivateTextsSecret",
		"my_secret_token",
		"oauth_acc_1",
		"oidc_id_2",
		"TupleSecretApiKey",
		"ObjSecretAuth",
		"ObjSecretXApiKey",
		"ObjSecretCookie",
		"CamelXApiKey",
		"CamelAuthToken",
		"CamelClientSecret",
		"CamelSessionToken",
		"CamelBearerToken",
		"CamelIdToken",
		"CamelCsrfToken",
		"AcronymApiKey",
	}
	for _, secret := range forbidden {
		if strings.Contains(res.EventsJSON, secret) {
			t.Fatalf("bypass test leaked %q in %s", secret, res.EventsJSON)
		}
	}

	required := []string{
		"VisibleTextMutation",
		"VisibleSearchQuery",
		"application/json",
		"state=keepstate",
		"email=alice@example.com",
		`"inputType":"text"`,
	}
	for _, want := range required {
		if !strings.Contains(res.EventsJSON, want) {
			t.Fatalf("bypass test over-redacted %q in %s", want, res.EventsJSON)
		}
	}

	// Non-string sensitive 2-tuple values, Basic/x-api-key/Cookie headers, and '@' in URL passwords must be scrubbed.
	tupleRes, err := replay.SanitizeAndValidate(`[{"type":"network","timestamp":1700000001000,"data":{"pair":["api_key",987654321]}}]`)
	if err != nil {
		t.Fatalf("tuple SanitizeAndValidate err = %v", err)
	}
	if strings.Contains(tupleRes.EventsJSON, "987654321") {
		t.Fatalf("non-string sensitive tuple leaked: %s", tupleRes.EventsJSON)
	}

	scrubbed := replay.ScrubLogText("Authorization: Basic dXNlcjpwYXNz\nx-api-key: raw-secret-123\nCookie: session_id=abc123def456\nhttps://user:p@ssword@example.com/v1")
	for _, secret := range []string{"dXNlcjpwYXNz", "raw-secret-123", "abc123def456", "p@ssword", "ssword"} {
		if strings.Contains(scrubbed, secret) {
			t.Fatalf("ScrubLogText leaked %q in %q", secret, scrubbed)
		}
	}
}
func TestScrubConsoleJSONAndPreviewCredentials(t *testing.T) {
	t.Parallel()

	const serialized = `{"password":"example password","nested":{"apiKey":"example key"},"tab":"history","number":9007199254740993}`
	for _, line := range []string{serialized, "console: " + serialized} {
		clean := replay.ScrubLogText(line)
		if strings.Contains(clean, "example password") || strings.Contains(clean, "example key") ||
			!strings.Contains(clean, "history") || !strings.Contains(clean, "9007199254740993") {
			t.Fatalf("unexpected scrubbed log: %s", clean)
		}
	}

	const rawURL = "https://preview.example.com/results?%61pi_key=example&X-Amz-Signature=sample&tab=history#view"
	const expectedURL = "https://preview.example.com/results?tab=history#view"
	if got := replay.ScrubURL(rawURL); got != expectedURL {
		t.Fatalf("ScrubURL = %q, want %q", got, expectedURL)
	}
}
