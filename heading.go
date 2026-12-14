package mdflow

// Heading is one entry of a document outline, as returned by [Parser.Headings].
//
// It is a derived view rather than a parse node, which is why it lives here and
// not in package token — where the name is taken by the token.Heading node kind.
type Heading struct {
	Level int
	Text  string
	// ID is the de-duplicated URL fragment for Text, from [Slugify]. Headings
	// fills it. Two headings that slugify the same are intro, then intro-1,
	// intro-2, and so on. A heading of only punctuation uses "section", because
	// an empty fragment is not a valid HTML id.
	ID string
}
