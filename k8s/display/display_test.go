package display

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func object(annotations map[string]string) *corev1.ConfigMap {
	return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "github", Annotations: annotations}}
}

const (
	github = "GitHub"
	other  = "other"
	triage = "triage"
)

func ptr[T any](v T) *T { return &v }

func manyTags(n int, prefix string) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	return tags
}

func TestTitleReadsAnnotationTrimmed(t *testing.T) {
	require.Equal(t, github, Title(object(map[string]string{TitleAnnotation: "  GitHub "})))
	require.Empty(t, Title(object(nil)))
}

func TestSetTitle(t *testing.T) {
	for name, tc := range map[string]struct {
		stored map[string]string
		title  *string
		want   map[string]string
	}{
		"omitted keeps":        {stored: map[string]string{TitleAnnotation: github}, title: nil, want: map[string]string{TitleAnnotation: github}},
		"set trims":            {stored: nil, title: ptr("  GitHub Enterprise "), want: map[string]string{TitleAnnotation: "GitHub Enterprise"}},
		"replace":              {stored: map[string]string{TitleAnnotation: github, other: "x"}, title: ptr("Git"), want: map[string]string{TitleAnnotation: "Git", other: "x"}},
		"blank removes":        {stored: map[string]string{TitleAnnotation: github, other: "x"}, title: ptr("  "), want: map[string]string{other: "x"}},
		"blank removes last":   {stored: map[string]string{TitleAnnotation: github}, title: ptr(""), want: nil},
		"blank without stored": {stored: nil, title: ptr(""), want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			obj := object(tc.stored)
			SetTitle(obj, tc.title)
			require.Equal(t, tc.want, obj.Annotations)
		})
	}
}

func TestSetTitleOnUnstructured(t *testing.T) {
	obj := &unstructured.Unstructured{Object: map[string]any{}}
	SetTitle(obj, ptr(github))
	require.Equal(t, github, Title(obj))
	SetTitle(obj, ptr(""))
	_, found, err := unstructured.NestedMap(obj.Object, "metadata", "annotations")
	require.NoError(t, err)
	require.False(t, found)
}

func TestTagsParsesLeniently(t *testing.T) {
	require.Equal(t, []string{triage, "kubernetes", "a-b"}, Tags(object(map[string]string{TagsAnnotation: " Triage ,kubernetes,,triage,bad_tag,-x,a-b"})))
	require.Nil(t, Tags(object(map[string]string{TagsAnnotation: ",,"})))
	require.Nil(t, Tags(object(nil)))
}

func TestSetTags(t *testing.T) {
	for name, tc := range map[string]struct {
		stored map[string]string
		tags   *[]string
		want   map[string]string
	}{
		"omitted keeps":    {stored: map[string]string{TagsAnnotation: triage}, tags: nil, want: map[string]string{TagsAnnotation: triage}},
		"set in order":     {stored: nil, tags: &[]string{triage, "kubernetes"}, want: map[string]string{TagsAnnotation: "triage,kubernetes"}},
		"empty removes":    {stored: map[string]string{TagsAnnotation: triage, other: "x"}, tags: &[]string{}, want: map[string]string{other: "x"}},
		"empty without":    {stored: nil, tags: &[]string{}, want: nil},
		"replace":          {stored: map[string]string{TagsAnnotation: triage}, tags: &[]string{"ops"}, want: map[string]string{TagsAnnotation: "ops"}},
		"longest tag":      {stored: nil, tags: &[]string{strings.Repeat("a", MaxTagLength)}, want: map[string]string{TagsAnnotation: strings.Repeat("a", MaxTagLength)}},
		"at the limit":     {stored: nil, tags: ptr(manyTags(MaxTags, "t")), want: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags, "t"), ",")}},
		"past limit, kept": {stored: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags+2, "t"), ",")}, tags: ptr(manyTags(MaxTags+1, "t")), want: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags+1, "t"), ",")}},
	} {
		t.Run(name, func(t *testing.T) {
			obj := object(tc.stored)
			require.NoError(t, SetTags(obj, tc.tags))
			require.Equal(t, tc.want, obj.Annotations)
		})
	}
}

func TestSetTagsRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		stored map[string]string
		tags   []string
		detail string
	}{
		"uppercase":         {tags: []string{"Triage"}, detail: `tag "Triage" must be`},
		"double hyphen":     {tags: []string{"a--b"}, detail: `tag "a--b" must be`},
		"empty":             {tags: []string{""}, detail: `tag "" must be`},
		"too long":          {tags: []string{strings.Repeat("a", MaxTagLength+1)}, detail: "longer than 63"},
		"repeat":            {tags: []string{triage, triage}, detail: "more than once"},
		"past limit":        {tags: manyTags(MaxTags+1, "t"), detail: "at most 50 tags"},
		"adding past limit": {stored: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags+1, "t"), ",")}, tags: append(manyTags(MaxTags+1, "t"), "new"), detail: "at most 50 tags"},
	} {
		t.Run(name, func(t *testing.T) {
			obj := object(tc.stored)
			err := SetTags(obj, &tc.tags)
			require.ErrorIs(t, err, ErrInvalidTags)
			require.ErrorContains(t, err, tc.detail)
			require.Equal(t, tc.stored, obj.Annotations)
		})
	}
}
