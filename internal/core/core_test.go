package core_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/to-be-continuous/open-composer/internal/core"
)

// Note: When external Go dependencies are added to go.mod, you can pair
// testing/synctest with pgregory.net/rapid (stateful PBT with shrinking)
// and go.uber.org/goleak (TestMain goroutine leak verification):
//
//   func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func TestParseKey(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		raw     string
		want    core.Key
		wantErr error
	}{
		{
			name: "valid key",
			raw:  "tenant_1:user-42",
			want: core.Key{Namespace: "tenant_1", Name: "user-42"},
		},
		{
			name:    "empty string",
			raw:     "",
			wantErr: core.ErrInvalidKey,
		},
		{
			name:    "missing separator",
			raw:     "noseparator",
			wantErr: core.ErrInvalidKey,
		},
		{
			name:    "extra separator",
			raw:     "a:b:c",
			wantErr: core.ErrInvalidKey,
		},
		{
			name:    "empty namespace",
			raw:     ":name",
			wantErr: core.ErrEmptySegment,
		},
		{
			name:    "empty name",
			raw:     "ns:",
			wantErr: core.ErrEmptySegment,
		},
		{
			name:    "uppercase rejected",
			raw:     "Tenant:user",
			wantErr: core.ErrInvalidKey,
		},
		{
			name:    "too long",
			raw:     strings.Repeat("a", 120) + ":" + strings.Repeat("b", 20),
			wantErr: core.ErrInvalidKey,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := core.ParseKey(tc.raw)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ParseKey(%q) error = %v, want %v", tc.raw, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseKey(%q) unexpected error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("ParseKey(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
			if got.String() != tc.raw {
				t.Fatalf("Key.String() = %q, want %q", got.String(), tc.raw)
			}
		})
	}
}

func TestStoreSetValidationAndCRUD(t *testing.T) {
	t.Parallel()

	store := core.NewStore()
	key, err := core.ParseKey("app:item")
	if err != nil {
		t.Fatalf("ParseKey() unexpected error: %v", err)
	}

	if err := store.Set(key, "bad", 0); !errors.Is(err, core.ErrInvalidTTL) {
		t.Fatalf("Set(ttl=0) error = %v, want %v", err, core.ErrInvalidTTL)
	}

	if err := store.Set(key, "ok", time.Minute); err != nil {
		t.Fatalf("Set() unexpected error: %v", err)
	}
	if store.Len() != 1 {
		t.Fatalf("Len() = %d, want 1", store.Len())
	}

	got, ok := store.Get(key)
	if !ok || got != "ok" {
		t.Fatalf("Get() = (%q, %v), want (%q, true)", got, ok, "ok")
	}

	store.Delete(key)
	if _, ok := store.Get(key); ok {
		t.Fatal("Get() after Delete() returned found, want missing")
	}
	if store.Len() != 0 {
		t.Fatalf("Len() after Delete() = %d, want 0", store.Len())
	}
}

func TestStoreJanitorExpiration(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		store := core.NewStore()
		done := store.StartJanitor(ctx, 50*time.Millisecond)
		defer func() {
			cancel()
			<-done
		}()

		key, err := core.ParseKey("auth:session")
		if err != nil {
			t.Fatalf("ParseKey() unexpected error: %v", err)
		}
		if err := store.Set(key, "active", 100*time.Millisecond); err != nil {
			t.Fatalf("Set() unexpected error: %v", err)
		}

		time.Sleep(80 * time.Millisecond)
		synctest.Wait()
		if got, ok := store.Get(key); !ok || got != "active" {
			t.Fatalf("before expiry: Get() = (%q, %v), want (%q, true)", got, ok, "active")
		}

		time.Sleep(80 * time.Millisecond)
		synctest.Wait()
		if _, ok := store.Get(key); ok {
			t.Fatal("after expiry: expected key to be evicted")
		}
		if store.Len() != 0 {
			t.Fatalf("after expiry: Len() = %d, want 0", store.Len())
		}
	})
}

func TestStoreJanitorDefaultInterval(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		store := core.NewStore()
		done := store.StartJanitor(ctx, 0)
		cancel()
		<-done
	})
}

func TestStoreStateMachineProperty(t *testing.T) {
	t.Parallel()

	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789_-"
	rng := rand.New(rand.NewPCG(42, 99))

	randomSegment := func() string {
		n := 1 + rng.IntN(8)
		buf := make([]byte, n)
		for i := range n {
			buf[i] = alphabet[rng.IntN(len(alphabet))]
		}
		return string(buf)
	}

	// Property 1: ParseKey and String satisfy a strict round-trip invariant.
	keys := make([]core.Key, 0, 24)
	for range 24 {
		raw := randomSegment() + ":" + randomSegment()
		parsed, err := core.ParseKey(raw)
		if err != nil {
			t.Fatalf("ParseKey(%q) unexpected error: %v", raw, err)
		}
		again, err := core.ParseKey(parsed.String())
		if err != nil || again != parsed {
			t.Fatalf("round-trip failed for %q: got %+v (err=%v), want %+v", raw, again, err, parsed)
		}
		keys = append(keys, parsed)
	}

	// Property 2: Store transitions match a plain map model over deterministic random ops.
	store := core.NewStore()
	model := make(map[core.Key]string)

	for range 200 {
		key := keys[rng.IntN(len(keys))]
		switch rng.IntN(3) {
		case 0:
			val := randomSegment()
			if err := store.Set(key, val, time.Hour); err != nil {
				t.Fatalf("Set(%s) unexpected error: %v", key, err)
			}
			model[key] = val
		case 1:
			store.Delete(key)
			delete(model, key)
		default:
			store.PurgeExpired()
		}

		if store.Len() != len(model) {
			t.Fatalf("Len() = %d, want %d", store.Len(), len(model))
		}
		for k, want := range model {
			got, ok := store.Get(k)
			if !ok || got != want {
				t.Fatalf("Get(%s) = (%q, %v), want (%q, true)", k, got, ok, want)
			}
		}
	}
}

func FuzzParseKey(f *testing.F) {
	f.Add("tenant:user_1")
	f.Add("")
	f.Add(":missing")
	f.Add("missing:")
	f.Add("a:b:c")
	f.Add("\x00\xff")

	f.Fuzz(func(t *testing.T, raw string) {
		parsed, err := core.ParseKey(raw)
		if err != nil {
			return
		}
		again, err := core.ParseKey(parsed.String())
		if err != nil || again != parsed {
			t.Fatalf("round-trip mismatch for %q: got %+v (err=%v), want %+v", raw, again, err, parsed)
		}
	})
}
