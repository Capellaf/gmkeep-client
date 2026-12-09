package app

import (
	"os"
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/i18n"
)

// The tests check the Portuguese texts, whatever the language of the machine that runs them.
func TestMain(m *testing.M) {
	i18n.Set(i18n.PT)
	os.Exit(m.Run())
}
