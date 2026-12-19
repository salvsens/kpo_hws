package api_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
)

func TestParseUserID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr error
	}{
		{
			name:    "valid ascii id",
			raw:     "user_01-a.b",
			want:    "user_01-a.b",
			wantErr: nil,
		},
		{
			name:    "trims surrounding spaces",
			raw:     "  Alice-42  ",
			want:    "Alice-42",
			wantErr: nil,
		},
		{
			name:    "max length 64",
			raw:     strings.Repeat("a", 64),
			want:    strings.Repeat("a", 64),
			wantErr: nil,
		},
		{
			name:    "empty string",
			raw:     "   ",
			want:    "",
			wantErr: api.ErrInvalidUserID,
		},
		{
			name:    "exceeds max length",
			raw:     strings.Repeat("a", 65),
			want:    "",
			wantErr: api.ErrInvalidUserID,
		},
		{
			name:    "contains space inside",
			raw:     "user 1",
			want:    "",
			wantErr: api.ErrInvalidUserID,
		},
		{
			name:    "non ascii character",
			raw:     "иван",
			want:    "",
			wantErr: api.ErrInvalidUserID,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := api.ParseUserID(tc.raw)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseUserID(%q) error = %v, want %v", tc.raw, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("ParseUserID(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestUserIDFromRequest(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	req.Header.Set(api.HeaderUserID, "student-7")

	got, err := api.UserIDFromRequest(req)
	if err != nil {
		t.Fatalf("UserIDFromRequest() error = %v, want nil", err)
	}
	if got != "student-7" {
		t.Errorf("UserIDFromRequest() = %q, want %q", got, "student-7")
	}

	missingReq := httptest.NewRequest(http.MethodGet, "/orders", nil)

	_, err = api.UserIDFromRequest(missingReq)

	if !errors.Is(err, api.ErrInvalidUserID) {
		t.Fatalf("UserIDFromRequest(missing) error = %v, want %v", err, api.ErrInvalidUserID)
	}
}

func TestValidateAmount(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		amount  int64
		wantErr error
	}{
		{
			name:    "positive amount",
			amount:  100,
			wantErr: nil,
		},
		{
			name:    "zero amount",
			amount:  0,
			wantErr: api.ErrInvalidAmount,
		},
		{
			name:    "negative amount",
			amount:  -50,
			wantErr: api.ErrInvalidAmount,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := api.ValidateAmount(tc.amount)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateAmount(%d) error = %v, want %v", tc.amount, err, tc.wantErr)
			}
		})
	}
}

func TestParseDescription(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr error
	}{
		{
			name:    "valid utf8 description",
			raw:     "  Новогодняя кружка ВШЭ  ",
			want:    "Новогодняя кружка ВШЭ",
			wantErr: nil,
		},
		{
			name:    "max 500 runes",
			raw:     strings.Repeat("я", 500),
			want:    strings.Repeat("я", 500),
			wantErr: nil,
		},
		{
			name:    "empty description",
			raw:     " \t\n ",
			want:    "",
			wantErr: api.ErrInvalidDescription,
		},
		{
			name:    "exceeds 500 runes",
			raw:     strings.Repeat("я", 501),
			want:    "",
			wantErr: api.ErrInvalidDescription,
		},
		{
			name:    "invalid utf8 bytes",
			raw:     string([]byte{0xff, 0xfe}),
			want:    "",
			wantErr: api.ErrInvalidDescription,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := api.ParseDescription(tc.raw)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseDescription(%q) error = %v, want %v", tc.raw, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("ParseDescription(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseUUID(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr error
	}{
		{
			name:    "valid lowercase uuid",
			raw:     "550e8400-e29b-41d4-a716-446655440000",
			want:    "550e8400-e29b-41d4-a716-446655440000",
			wantErr: nil,
		},
		{
			name:    "normalizes uppercase uuid",
			raw:     " 550E8400-E29B-41D4-A716-446655440000 ",
			want:    "550e8400-e29b-41d4-a716-446655440000",
			wantErr: nil,
		},
		{
			name:    "wrong length",
			raw:     "550e8400-e29b-41d4-a716",
			want:    "",
			wantErr: api.ErrInvalidOrderID,
		},
		{
			name:    "missing hyphen",
			raw:     "550e84000e29b-41d4-a716-446655440000",
			want:    "",
			wantErr: api.ErrInvalidOrderID,
		},
		{
			name:    "non hex symbol",
			raw:     "550e8400-e29b-41d4-a716-44665544000z",
			want:    "",
			wantErr: api.ErrInvalidOrderID,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := api.ParseUUID(tc.raw)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseUUID(%q) error = %v, want %v", tc.raw, err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("ParseUUID(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestNewUUID(t *testing.T) {
	t.Parallel()

	first := api.NewUUID()
	second := api.NewUUID()

	if _, err := api.ParseUUID(first); err != nil {
		t.Fatalf("ParseUUID(NewUUID()) error = %v", err)
	}
	if first == second {
		t.Errorf("NewUUID() produced duplicate value %q", first)
	}
}
