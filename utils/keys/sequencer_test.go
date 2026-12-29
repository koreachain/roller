package keys

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dymensionxyz/roller/cmd/consts"
)

func TestOsKeyringPswFileCreationAndPreservation(t *testing.T) {
	tests := []struct {
		name     string
		create   func(string) error
		fileName consts.OsKeyringPwdFileName
	}{
		{
			name:     "sequencer passphrase file",
			create:   CreateSequencerOsKeyringPswFile,
			fileName: consts.OsKeyringPwdFileNames.RollApp,
		},
		{
			name:     "da passphrase file",
			create:   CreateDaOsKeyringPswFile,
			fileName: consts.OsKeyringPwdFileNames.Da,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			fp := filepath.Join(home, string(tt.fileName))

			if err := tt.create(home); err != nil {
				t.Fatalf("failed to create passphrase file: %v", err)
			}
			initial, err := os.ReadFile(fp)
			if err != nil {
				t.Fatalf("failed to read passphrase file: %v", err)
			}
			if len(initial) != 24 {
				t.Fatalf("expected 24-byte passphrase, got %d", len(initial))
			}

			if err := tt.create(home); err != nil {
				t.Fatalf("failed on repeated call: %v", err)
			}
			after, err := os.ReadFile(fp)
			if err != nil {
				t.Fatalf("failed to read passphrase file: %v", err)
			}
			if string(after) != string(initial) {
				t.Fatalf("passphrase was regenerated: %q != %q", after, initial)
			}
		})
	}
}
