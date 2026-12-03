package site

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSitesUsingTheme(t *testing.T) {
	repo := newFakeRepo()
	repo.customization["s1"] = Customization{Document: []byte(`{"active_theme":"aurora"}`)}
	repo.customization["s2"] = Customization{Document: []byte(`{"active_theme":"night"}`)}
	repo.customization["s3"] = Customization{Document: []byte(`{"active_theme":"aurora","theme":{}}`)}
	// A corrupt document is skipped instead of making deletion impossible.
	repo.customization["s4"] = Customization{Document: []byte(`{`)}
	service := newService(t, repo)

	sites, err := service.SitesUsingTheme(context.Background(), "aurora")
	require.NoError(t, err)
	require.Equal(t, []string{"s1", "s3"}, sites)

	none, err := service.SitesUsingTheme(context.Background(), "missing")
	require.NoError(t, err)
	require.Empty(t, none)

	empty, err := service.SitesUsingTheme(context.Background(), " ")
	require.NoError(t, err)
	require.Empty(t, empty)
}
