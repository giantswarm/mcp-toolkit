package k8s

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DisplayNameAnnotation holds the name people see for an object in place of
// metadata.name, trimmed. The key is shared with the developer portal, muster
// and the Agent Platform managers.
const DisplayNameAnnotation = "ui.giantswarm.io/display-name"

// TagsAnnotation holds the words UIs filter and group an object by,
// comma-joined in order (e.g. "triage,kubernetes"). The key and the tag form
// are shared with the developer portal, muster and the Agent Platform
// managers.
const TagsAnnotation = "ui.giantswarm.io/tags"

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

// DisplayName is obj's display name: its DisplayNameAnnotation, trimmed,
// empty when it has none.
func DisplayName(obj metav1.Object) string {
	return strings.TrimSpace(obj.GetAnnotations()[DisplayNameAnnotation])
}

// SetDisplayName applies a write's display name to obj. nil keeps the
// annotation, a blank name removes it, and any other name replaces it,
// trimmed.
func SetDisplayName(obj metav1.Object, name *string) {
	if name == nil {
		return
	}
	trimmed := strings.TrimSpace(*name)
	if trimmed == "" {
		removeAnnotation(obj, DisplayNameAnnotation)
		return
	}
	setAnnotation(obj, DisplayNameAnnotation, trimmed)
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
