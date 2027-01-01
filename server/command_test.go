package server

import "testing"

// Errors of commands are shown as sentences, also those of plugins in other languages.
func TestSentence(t *testing.T) {
	for text, want := range map[string]string{
		"the item is gone": "The item is gone.", "": "That didn't work.", "é": "É.", "Already good!": "Already good!", "really?": "Really?",
		"پول کافی ندارید": "پول کافی ندارید.", "چرا؟": "چرا؟", "钱不够。": "钱不够。",
	} {
		if got := sentence(text); got != want {
			t.Errorf("%q became %q", text, got)
		}
	}
}
