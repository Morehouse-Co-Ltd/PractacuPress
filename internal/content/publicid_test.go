package content

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewPublicIDIsRandomAlphanumericKey(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id, err := newPublicID()
		require.NoError(t, err)
		require.Len(t, id, publicIDLength)
		require.Regexp(t, regexp.MustCompile(`^[0-9a-z]+$`), id)
		require.Regexp(t, `[0-9]`, id)
		require.Regexp(t, `[a-z]`, id)
		require.False(t, seen[id], "the random public id must not repeat")
		seen[id] = true
	}
}

func TestNewNumericIDIsEightRandomDigits(t *testing.T) {
	first, err := newNumericID()
	require.NoError(t, err)
	require.Len(t, first, 8)
	require.Regexp(t, `^[1-9][0-9]{7}$`, first)

	for i := 0; i < 100; i++ {
		id, err := newNumericID()
		require.NoError(t, err)
		require.Len(t, id, 8)
		require.Regexp(t, `^[1-9][0-9]{7}$`, id)
	}
	second, err := newNumericID()
	require.NoError(t, err)
	require.NotEqual(t, first, second, "successive random numeric ids should differ")
}
