package item

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestWhyNotForSale(t *testing.T) {
	seller, buyer := uuid.New(), uuid.New()
	tests := []struct {
		name   string
		seller uuid.UUID
		status string
		hidden bool
		want   error
	}{
		{"sold", seller, StatusSold, false, ErrNotAvailable},
		{"own item", buyer, StatusListed, false, ErrOwnItem},
		{"own sold item", buyer, StatusSold, false, ErrOwnItem},
		{"someone else's standby", seller, StatusStandby, false, ErrNotFound},
		{"suspended", seller, StatusSuspended, false, ErrNotFound},
		{"hidden", seller, StatusSold, true, ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := whyNotForSale(tt.seller, tt.status, tt.hidden, buyer); !errors.Is(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
