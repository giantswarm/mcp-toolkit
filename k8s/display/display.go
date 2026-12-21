// Package display reads and writes the title and tags people see for a
// Kubernetes object, as the developer portal, muster and the Agent Platform
// managers share them: two annotations on the object.
//
// The title is the human-readable name a UI shows in place of
// metadata.name, as MCP's title and A2A's name are; the tags are free-form
// words a UI filters and groups by, as A2A's tags are.
package display

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TitleAnnotation holds an object's title, trimmed.
const TitleAnnotation = "ui.giantswarm.io/display-name"

// TagsAnnotation holds an object's tags, comma-joined in order
// (e.g. "triage,kubernetes").
const TagsAnnotation = "ui.giantswarm.io/tags"

// Annotations are the annotations this package writes. Pass them to
// k8s.ETag and k8s.CheckETag so that a change of the title or the tags
// changes an object's etag: metadata changes do not raise a custom
// resource's generation.
var Annotations = []string{TitleAnnotation, TagsAnnotation}

// TagPattern is the form of one tag: lowercase letters and digits,
// optionally joined by single hyphens.
const TagPattern = `^[a-z0-9]+(-[a-z0-9]+)*$`

var tagPattern = regexp.MustCompile(TagPattern)

// MaxTagLength is the longest tag accepted, in characters.
const MaxTagLength = 63

// MaxTags is the most tags a write may add up to.
const MaxTags = 50

// ErrInvalidTags is the kind of SetTags' and ValidateTags' errors, for
// errors.Is. An error's text is its detail, written for the person who sent
// the tags.
var ErrInvalidTags = errors.New("invalid tags")

// Title is obj's title: its TitleAnnotation, empty when it has none.
func Title(obj metav1.Object) string {
	return strings.TrimSpace(obj.GetAnnotations()[TitleAnnotation])
}

// SetTitle applies a write's title to obj. nil keeps the annotation, a blank
// title removes it, and any other title replaces it, trimmed.
func SetTitle(obj metav1.Object, title *string) {
	if title == nil {
		return
	}
	trimmed := strings.TrimSpace(*title)
	if trimmed == "" {
		removeAnnotation(obj, TitleAnnotation)
		return
	}
	setAnnotation(obj, TitleAnnotation, trimmed)
}

// Tags are obj's tags, read from its TagsAnnotation: each entry trimmed and
// lowercased, entries that are not valid tags and repeats dropped. A
// malformed annotation set by hand never fails a read. Nil when none
// remains.
func Tags(obj metav1.Object) []string {
	var tags []string
	for _, entry := range strings.Split(obj.GetAnnotations()[TagsAnnotation], ",") {
		tag := strings.ToLower(strings.TrimSpace(entry))
		if checkTag(tag) == nil && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}

// SetTags checks a write's tags against the tags obj holds (ValidateTags)
// and applies them. nil keeps the annotation, an empty list removes it, and
// any other list replaces it. A refusal wraps ErrInvalidTags and leaves obj
// unchanged.
func SetTags(obj metav1.Object, tags *[]string) error {
	if tags == nil {
		return nil
	}
	if err := ValidateTags(*tags, Tags(obj)); err != nil {
		return err
	}
	if len(*tags) == 0 {
		removeAnnotation(obj, TagsAnnotation)
		return nil
	}
	setAnnotation(obj, TagsAnnotation, strings.Join(*tags, ","))
	return nil
}

// ValidateTags checks tags as a write sends them, in their stored form: each
// matches TagPattern, is at most MaxTagLength characters and appears once,
// and there are at most MaxTags of them unless none is new to stored. A list
// set past the limit by hand or by GitOps can be sent back or shortened;
// only adding to it is refused. A create passes nil as stored. Its error
// wraps ErrInvalidTags.
func ValidateTags(tags, stored []string) error {
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if err := checkTag(tag); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidTags, err)
		}
		if _, dup := seen[tag]; dup {
			return fmt.Errorf("%w: tag %q appears more than once", ErrInvalidTags, tag)
		}
		seen[tag] = struct{}{}
	}
	isNew := func(tag string) bool { return !slices.Contains(stored, tag) }
	if len(tags) > MaxTags && slices.ContainsFunc(tags, isNew) {
		return fmt.Errorf("%w: at most %d tags", ErrInvalidTags, MaxTags)
	}
	return nil
}

func checkTag(tag string) error {
	if len(tag) > MaxTagLength {
		return fmt.Errorf("tag %q is longer than %d characters", tag, MaxTagLength)
	}
	if !tagPattern.MatchString(tag) {
		return fmt.Errorf("tag %q must be lowercase letters and digits, optionally joined by single hyphens", tag)
	}
	return nil
}

func removeAnnotation(obj metav1.Object, key string) {
	annotations := obj.GetAnnotations()
	if _, ok := annotations[key]; !ok {
		return
	}
	delete(annotations, key)
	if len(annotations) == 0 {
		annotations = nil
	}
	obj.SetAnnotations(annotations)
}

func setAnnotation(obj metav1.Object, key, value string) {
	annotations := obj.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}
	annotations[key] = value
	obj.SetAnnotations(annotations)
}
