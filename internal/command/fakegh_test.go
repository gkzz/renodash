package command

import (
	"testing"

	"github.com/gkzz/renodash/internal/testutil"
)

func TestMain(m *testing.M) {
	testutil.RunWithFakeGH(m)
}
