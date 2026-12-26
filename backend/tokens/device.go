package tokens

import (
	"strings"

	"go.laravel.com/web"
)

// named are looked for in this order, since most browsers also say the names of others.
var (
	browsers = [][2]string{
		{"Edg", "Edge"}, {"OPR/", "Opera"}, {"SamsungBrowser/", "Samsung Internet"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
		{"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
	}
	systems = [][2]string{
		{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"}, {"CrOS", "ChromeOS"},
		{"Mac OS X", "macOS"}, {"Linux", "Linux"},
	}
)

// Device is what a person would call where a request comes from: "Chrome, Windows". The
// whole header would say more about them than is needed to recognize it.
func Device(r *web.Request) string {
	agent := r.Header.Get("User-Agent")
	name := func(known [][2]string) string {
		for _, one := range known {
			if strings.Contains(agent, one[0]) {
				return one[1]
			}
		}

		return ""
	}
	browser, system := name(browsers), name(systems)
	switch {
	case browser != "" && system != "":
		return browser + ", " + system
	case browser != "" || system != "":
		return browser + system
	}
	program, _, _ := strings.Cut(agent, "/")
	letters := []rune(strings.ToValidUTF8(strings.TrimSpace(program), ""))

	return string(letters[:min(len(letters), 80)])
}
