package sites

import (
	"net/url"
	"strings"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

// Adapters lists implementations, not permission to contact their sources.
func Adapters() []scraper.Adapter {
	return []scraper.Adapter{
		NewBkmkitap(), NewKitapyurdu(), NewDR(), NewPandora(), NewIdefix(),
		NewAmazon(), NewTrendyol(), NewHepsiburada(),
		NewNadirkitap(), NewLetgo(), NewDolap(), NewGardrops(),
	}
}

func sourceFor(domain string) scraper.Source {
	s, _ := Lookup(domain)
	return s
}

func queryText(q offer.Query) string {
	if q.ISBN != "" {
		return q.ISBN
	}
	return q.Text
}

func productURL(domain, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") || strings.Contains(href, `\`) {
		return ""
	}
	domain = strings.TrimPrefix(domain, "www.")
	base := url.URL{Scheme: "https", Host: "www." + domain, Path: "/"}
	u, err := base.Parse(href)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.TrimPrefix(strings.ToLower(u.Host), "www.") != domain {
		return ""
	}
	for part := range strings.SplitSeq(strings.ToLower(u.Path), "/") {
		switch part {
		case "cart", "checkout", "buy", "sepet", "sepeteekle", "sepete-ekle", "siparis", "hizli-siparis", "login", "logout":
			return ""
		}
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ""
	}
	for key := range params {
		k := strings.ToLower(key)
		switch k {
		case "action", "token", "access_token", "session", "sessionid", "password", "api_key":
			return ""
		case "gclid", "fbclid", "ref_":
			params.Del(key)
		default:
			if strings.HasPrefix(k, "utm_") {
				params.Del(key)
			}
		}
	}
	u.Fragment = ""
	u.RawQuery = params.Encode()
	if u.Path == "/" && u.RawQuery == "" {
		return ""
	}
	return u.String()
}
