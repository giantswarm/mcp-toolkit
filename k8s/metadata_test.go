package k8s

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func metadataObject(annotations map[string]string) *corev1.ConfigMap {
	return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "github", Annotations: annotations}}
}

const (
	githubName = "GitHub"
	otherKey   = "other"
	triageTag  = "triage"
)

func manyTags(n int, prefix string) []string {
	tags := make([]string, n)
	for i := range tags {
		tags[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	return tags
}

func TestDisplayNameReadsAnnotationTrimmed(t *testing.T) {
	require.Equal(t, githubName, DisplayName(metadataObject(map[string]string{DisplayNameAnnotation: "  GitHub "})))
	require.Empty(t, DisplayName(metadataObject(nil)))
}

func TestSetDisplayName(t *testing.T) {
	for name, tc := range map[string]struct {
		stored map[string]string
		name   *string
		want   map[string]string
	}{
		"omitted keeps":        {stored: map[string]string{DisplayNameAnnotation: githubName}, name: nil, want: map[string]string{DisplayNameAnnotation: githubName}},
		"set trims":            {stored: nil, name: new("  GitHub Enterprise "), want: map[string]string{DisplayNameAnnotation: "GitHub Enterprise"}},
		"replace":              {stored: map[string]string{DisplayNameAnnotation: githubName, otherKey: "x"}, name: new("Git"), want: map[string]string{DisplayNameAnnotation: "Git", otherKey: "x"}},
		"blank removes":        {stored: map[string]string{DisplayNameAnnotation: githubName, otherKey: "x"}, name: new("  "), want: map[string]string{otherKey: "x"}},
		"blank removes last":   {stored: map[string]string{DisplayNameAnnotation: githubName}, name: new(""), want: nil},
		"blank without stored": {stored: nil, name: new(""), want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			obj := metadataObject(tc.stored)
			SetDisplayName(obj, tc.name)
			require.Equal(t, tc.want, obj.Annotations)
		})
	}
}

func TestSetDisplayNameOnUnstructured(t *testing.T) {
	obj := &unstructured.Unstructured{Object: map[string]any{}}
	SetDisplayName(obj, new(githubName))
	require.Equal(t, githubName, DisplayName(obj))
	SetDisplayName(obj, new(""))
	_, found, err := unstructured.NestedMap(obj.Object, "metadata", "annotations")
	require.NoError(t, err)
	require.False(t, found)
}

func TestTagsParsesLeniently(t *testing.T) {
	require.Equal(t, []string{triageTag, "kubernetes", "a-b"}, Tags(metadataObject(map[string]string{TagsAnnotation: " Triage ,kubernetes,,triage,bad_tag,-x,a-b"})))
	require.Nil(t, Tags(metadataObject(map[string]string{TagsAnnotation: ",,"})))
	require.Nil(t, Tags(metadataObject(nil)))
}

func TestSetTags(t *testing.T) {
	for name, tc := range map[string]struct {
		stored map[string]string
		tags   *[]string
		want   map[string]string
	}{
		"omitted keeps":    {stored: map[string]string{TagsAnnotation: triageTag}, tags: nil, want: map[string]string{TagsAnnotation: triageTag}},
		"set in order":     {stored: nil, tags: &[]string{triageTag, "kubernetes"}, want: map[string]string{TagsAnnotation: "triage,kubernetes"}},
		"empty removes":    {stored: map[string]string{TagsAnnotation: triageTag, otherKey: "x"}, tags: &[]string{}, want: map[string]string{otherKey: "x"}},
		"empty without":    {stored: nil, tags: &[]string{}, want: nil},
		"replace":          {stored: map[string]string{TagsAnnotation: triageTag}, tags: &[]string{"ops"}, want: map[string]string{TagsAnnotation: "ops"}},
		"longest tag":      {stored: nil, tags: &[]string{strings.Repeat("a", MaxTagLength)}, want: map[string]string{TagsAnnotation: strings.Repeat("a", MaxTagLength)}},
		"at the limit":     {stored: nil, tags: new(manyTags(MaxTags, "t")), want: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags, "t"), ",")}},
		"past limit, kept": {stored: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags+2, "t"), ",")}, tags: new(manyTags(MaxTags+1, "t")), want: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags+1, "t"), ",")}},
	} {
		t.Run(name, func(t *testing.T) {
			obj := metadataObject(tc.stored)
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
		"repeat":            {tags: []string{triageTag, triageTag}, detail: "more than once"},
		"past limit":        {tags: manyTags(MaxTags+1, "t"), detail: "at most 50 tags"},
		"adding past limit": {stored: map[string]string{TagsAnnotation: strings.Join(manyTags(MaxTags+1, "t"), ",")}, tags: append(manyTags(MaxTags+1, "t"), "new"), detail: "at most 50 tags"},
	} {
		t.Run(name, func(t *testing.T) {
			obj := metadataObject(tc.stored)
			err := SetTags(obj, &tc.tags)
			require.ErrorIs(t, err, ErrInvalidTags)
			require.ErrorContains(t, err, tc.detail)
			require.Equal(t, tc.stored, obj.Annotations)
		})
	}
}
