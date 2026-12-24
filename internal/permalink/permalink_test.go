package permalink

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPathRendersBuiltInStructures(t *testing.T) {
	date := time.Date(2026, 11, 19, 8, 30, 0, 0, time.UTC)
	item := Item{Kind: "article", ID: "art_42", Slug: "quiet-yard", NumericID: "87654321", Date: date}
	cases := []struct {
		structure Structure
		want      string
	}{
		{StructureLegacy, "/a/quiet-yard"},
		{StructureDateName, "/2026/11/19/quiet-yard"},
		{StructureMonthName, "/2026/11/quiet-yard"},
		{StructureNumeric, "/archives/87654321"},
		{StructurePostName, "/quiet-yard"},
	}
	for _, test := range cases {
		settings := Defaults()
		settings.ArticleStructure = test.structure
		require.Equal(t, test.want, Path(settings, item))
		if test.structure == StructureNumeric {
			require.NotContains(t, Path(settings, item), item.ID)
		}
	}
}

func TestDefaultsUseArticleName(t *testing.T) {
	settings := Defaults()
	require.Equal(t, StructurePostName, settings.ArticleStructure)
	require.Equal(t, StructurePostName, settings.PostStructure)
	require.Equal(t, "/quiet-yard", Path(settings, Item{
		Kind: "article", ID: "art_42", Slug: "quiet-yard",
	}))
	require.Equal(t, "/release", Path(settings, Item{
		Kind: "post", ID: "post_9", Slug: "release",
	}))
}

func TestCustomStructureAndPostFollowSettings(t *testing.T) {
	settings := Defaults()
	settings.ArticleStructure = StructureCustom
	settings.ArticleCustom = "/stories/%year%/%postname%-%post_id%"
	settings.PostsFollow = true
	item := Item{
		Kind: "post", ID: "post_9", Slug: "release", Date: time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC),
	}
	require.Equal(t, "/stories/2026/release-post_9", Path(settings, item))

	matches := Match("/stories/2026/release-post_9", settings)
	require.Equal(t, []Candidate{{Kind: "article", Key: "release"}, {Kind: "post", Key: "release"}}, matches)
}

func TestMatchKeepsPreviousStructureAliases(t *testing.T) {
	settings := Defaults()
	settings.ArticleStructure = StructurePostName
	settings.ArticleAliases = []Pattern{{Structure: StructureDateName}}

	require.Equal(t, []Candidate{{Kind: "article", Key: "hello"}}, Match("/2025/05/01/hello", settings))
}

func TestValidateCustomizationRejectsMalformedTemplate(t *testing.T) {
	err := ValidateCustomization([]byte(`{"seo":{"permalinks":{"article_structure":"custom","article_custom":"/news/%unknown%"}}}`))
	require.ErrorIs(t, err, ErrInvalidSettings)
	require.Error(t, ValidateCustom("/%year%"))
	require.NoError(t, ValidateCustom("/%year%/%postname%"))
}

func TestParseCustomizationKeepsDefaultsForLegacyDocument(t *testing.T) {
	require.Equal(t, Defaults(), ParseCustomization([]byte(`{"seo":{"indexable":true}}`)))
}

func TestPlainPathAndExtendedTokens(t *testing.T) {
	date := time.Date(2026, 11, 19, 8, 30, 15, 0, time.UTC)
	item := Item{
		Kind: "article", ID: "art_42", Slug: "quiet-yard", Date: date,
		Category: "cat_9", Author: "usr_7", PublicID: "a1b2c3d4e5f6g7h8i9",
	}

	settings := Defaults()
	settings.ArticleStructure = StructurePlain
	require.Equal(t, "/?p=a1b2c3d4e5f6g7h8i9", Path(settings, item))
	withoutPublicID := item
	withoutPublicID.PublicID = ""
	require.Equal(t, "/?p=quiet-yard", Path(settings, withoutPublicID))
	require.NotContains(t, Path(settings, item), item.ID)

	settings.ArticleStructure = StructureCustom
	settings.ArticleCustom = "/%year%/%monthnum%/%day%/%hour%/%minute%/%second%/%category%/%author%/%postname%-%post_id%.html"
	path := "/2026/11/19/08/30/15/cat_9/usr_7/quiet-yard-art_42.html"
	require.Equal(t, path, Path(settings, item))
	require.Equal(t, []Candidate{{Kind: "article", Key: "quiet-yard"}}, Match(path, settings))
	require.NoError(t, ValidateCustom(settings.ArticleCustom))
}

func TestTaxonomyBaseValidation(t *testing.T) {
	require.True(t, ValidTaxonomyBase(""))
	require.True(t, ValidTaxonomyBase("topics"))
	require.True(t, ValidTaxonomyBase("/topic-1/"))
	require.False(t, ValidTaxonomyBase("bad/path"))
	require.False(t, ValidTaxonomyBase("-bad"))
	require.False(t, ValidTaxonomyBase("bad path"))

	document := []byte(`{"seo":{"permalinks":{"article_structure":"post_name","post_structure":"post_name","category_base":"topics","tag_base":"labels"}}}`)
	require.NoError(t, ValidateCustomization(document))
	parsed := ParseCustomization(document)
	require.Equal(t, "topics", parsed.CategoryBase)
	require.Equal(t, "labels", parsed.TagBase)
}
