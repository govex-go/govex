package parser

import "testing"

func TestIssue166LexerEscapesAndComments(t *testing.T) {
	t.Run("quoted string escapes", func(t *testing.T) {
		p := &parser{src: `"a\nb\t\"c\"\\d"`, line: 1}
		got, err := p.readQuotedString()
		if err != nil {
			t.Fatalf("readQuotedString error: %v", err)
		}
		want := "a\nb\t\"c\"\\d"
		if got != want {
			t.Errorf("quoted string escapes: got %q, want %q", got, want)
		}
	})

	cases := []struct {
		name string
		src  string
		want string
	}{
		{"block comment with closer", "a /* ) */ b) rest", "a /* ) */ b"},
		{"line comment with closer", "a // )\n b) rest", "a // )\n b"},
		{"line comment with brace", "x // }\n) rest", "x // }\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &parser{src: tc.src, line: 1}
			got := p.readUntilMatching('(', ')')
			if got != tc.want {
				t.Errorf("delimiter matching: got %q, want %q", got, tc.want)
			}
		})
	}

	if got := splitTopLevel("a /* , */ b, c // ,\n, d", ','); len(got) != 3 {
		t.Errorf("splitTopLevel with comments: got %d parts %q, want 3", len(got), got)
	}
	if got := splitTopLevel(`url string = "http://x", tag string = "/*", n int`, ','); len(got) != 3 {
		t.Errorf("splitTopLevel with comment-like strings: got %d parts %q, want 3", len(got), got)
	}
	if got := splitTopLevel("a int, b int // trailing", ','); len(got) != 2 {
		t.Errorf("splitTopLevel with unterminated line comment: got %d parts %q, want 2", len(got), got)
	}
}
