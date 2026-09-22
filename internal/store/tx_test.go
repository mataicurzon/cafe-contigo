package store

import (
	"context"
	"errors"
	"testing"
)

func TestStoreInTx(t *testing.T) {
	errTransaction := errors.New("transaction failed")
	tests := []struct {
		name    string
		fnError error
	}{
		{
			name: "transaction succeeds",
		},
		{
			name:    "transaction fails",
			fnError: errTransaction,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := Store{}
			called := false
			transaction := func(context.Context) error {
				called = true
				return test.fnError
			}

			err := store.InTx(context.Background(), transaction)
			if !called {
				t.Fatal("transaction function was not called")
			}
			if !errors.Is(err, test.fnError) {
				t.Fatalf("InTx() error = %v, want %v", err, test.fnError)
			}
		})
	}
}
