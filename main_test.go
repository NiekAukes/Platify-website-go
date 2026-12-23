package main

import "testing"

func TestYoutubeEmbed(t *testing.T) {
	const want = "https://www.youtube-nocookie.com/embed/bb1GohjaYPk"
	for link, want := range map[string]string{
		"https://www.youtube.com/watch?v=bb1GohjaYPk":            want,
		"https://m.youtube.com/watch?list=x&v=bb1GohjaYPk&t=3":   want,
		"https://www.youtube.com/embed/bb1GohjaYPk?si=SqpRNQEEJ": want,
		"https://youtube.com/shorts/bb1GohjaYPk":                 want,
		"https://youtu.be/bb1GohjaYPk?t=3":                       want,
		"youtu.be/bb1GohjaYPk":                                   want,
		"https://evil.com/embed/bb1GohjaYPk":                     "",
		"https://youtube.com.evil.com/embed/bb1GohjaYPk":         "",
		"https://evil.com/?u=https://youtu.be/bb1GohjaYPk":       "",
		"javascript:alert(1)":                                    "",
	} {
		if got := youtubeEmbed(link); got != want {
			t.Errorf("youtubeEmbed(%q) = %q, want %q", link, got, want)
		}
	}
}
