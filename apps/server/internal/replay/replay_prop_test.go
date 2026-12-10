package replay_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/replay"
)

func propReplayToken(rng *rand.Rand, n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var b strings.Builder
	b.Grow(n)
	for range n {
		b.WriteByte(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

func TestPropertyReplayOTPAndJSONSecretsAlwaysScrubbed(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0x2e91a904
	rng := rand.New(rand.NewPCG(seed, seed^0x9999))
	otpKeys := []string{
		"otp",
		"totp",
		"two_factor_code",
		"2fa",
		"one_time_code",
		"one-time-code",
		"verification_code",
		"api_key",
		"access_token",
	}

	for trial := range 100 {
		otpVal := fmt.Sprintf("%06d-%s", rng.IntN(1000000), propReplayToken(rng, 6))
		bearerVal := "sk-" + propReplayToken(rng, 22)
		key := otpKeys[rng.IntN(len(otpKeys))]

		// Build nested arbitrary depth (1..4) JSON object carrying the OTP/secret.
		depth := 1 + rng.IntN(4)
		var leaf any = map[string]any{
			key:       otpVal,
			"header":  "Authorization: Bearer " + bearerVal,
			"safeTag": fmt.Sprintf("tag-%d", trial),
		}
		for d := range depth {
			leaf = map[string]any{
				fmt.Sprintf("layer_%d", d): leaf,
			}
		}

		rawLeaf, marshalErr := json.Marshal(leaf)
		if marshalErr != nil {
			t.Fatalf("trial=%d: json.Marshal(leaf) err = %v", trial, marshalErr)
		}
		scrubbedJSON := replay.ScrubJSONAnySecrets(string(rawLeaf))
		var parsedCheck any
		if err := json.Unmarshal([]byte(scrubbedJSON), &parsedCheck); err != nil {
			t.Fatalf("trial=%d: ScrubJSONAnySecrets returned invalid JSON: %v", trial, err)
		}
		if strings.Contains(scrubbedJSON, otpVal) || strings.Contains(scrubbedJSON, bearerVal) {
			t.Fatalf("trial=%d: ScrubJSONAnySecrets leaked secret/OTP in %s", trial, scrubbedJSON)
		}

		events := []map[string]any{
			{
				"type":      "input",
				"timestamp": int64(1000 + trial),
				"data": map[string]any{
					"name":  key,
					"value": otpVal,
				},
			},
			{
				"type":      "network",
				"timestamp": int64(2000 + trial),
				"data": map[string]any{
					"url":     "https://api.example.com/v1/login?token=" + bearerVal,
					"headers": map[string]any{key: otpVal},
				},
			},
		}
		rawEvents, _ := json.Marshal(events)
		res, err := replay.SanitizeAndValidate(string(rawEvents))
		if err != nil {
			t.Fatalf("trial=%d: SanitizeAndValidate err = %v", trial, err)
		}
		if strings.Contains(res.EventsJSON, otpVal) || strings.Contains(res.EventsJSON, bearerVal) {
			t.Fatalf("trial=%d: SanitizeAndValidate leaked secret/OTP in %s", trial, res.EventsJSON)
		}
	}
}
