package ideas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Gathering reads figures by machine, and only from a source marked "api".
// Everything else is read by a person or an assistant, one page at a time,
// and written down with Add.

const (
	wikimediaSource = "wikimedia"
	wikimediaAPI    = "https://wikimedia.org/api/rest_v1/metrics/pageviews/per-article"
	// The last recentDays are compared with the baseDays before them. The
	// newest two days may not be counted yet.
	recentDays, baseDays, lagDays = 28, 84, 2
	// Fewer daily readers than this say nothing.
	minDailyViews = 50
)

// Gatherer reads open figures.
type Gatherer struct {
	Client *http.Client
	// Base is the API address (a test points it at a stand-in).
	Base string
	// Agent names this program to the source, which asks for it.
	Agent string
	// Pause is the wait between requests.
	Pause time.Duration
}

// NewGatherer reads the real API. contact, when set, is added to the
// program's name so the source can reach whoever runs it.
func NewGatherer(contact string) *Gatherer {
	agent := "idea-learner/1.0"
	if contact = strings.TrimSpace(contact); contact != "" {
		agent += " (" + contact + ")"
	}
	return &Gatherer{Client: &http.Client{Timeout: 20 * time.Second}, Base: wikimediaAPI, Agent: agent, Pause: time.Second}
}

// onHost reports whether an https address is on a host or below it.
func onHost(raw, host string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && host != "" && (u.Hostname() == host || strings.HasSuffix(u.Hostname(), "."+host))
}

// MayRead reports whether a program may read an address: it must be on a
// source that offers its figures to programs. An unknown address may not.
func (l *Library) MayRead(raw string) error {
	for _, s := range l.Sources {
		if onHost(raw, s.Host) {
			if s.Access == AccessAPI {
				return nil
			}
			return fmt.Errorf("%s may not be read by a program: %s", s.Name, s.Rule)
		}
	}
	return fmt.Errorf("%s is not a known source", raw)
}

// Gather refreshes the readership figures of every trait with articles. It
// returns what it could not read, in words; old figures for a trait stay
// when new ones cannot be read.
func (l *Library) Gather(ctx context.Context, g *Gatherer, now time.Time) (added int, notes []string, err error) {
	if err := l.MayRead(wikimediaAPI); err != nil {
		return 0, nil, err
	}
	for _, t := range l.Traits {
		for _, article := range t.Articles {
			recent, base, err := g.readers(ctx, article, now)
			if err != nil {
				if ctx.Err() != nil {
					return added, notes, ctx.Err()
				}
				notes = append(notes, fmt.Sprintf("%s: %v", article, err))
				continue
			}
			page := "https://wikimedia.org/api/rest_v1/metrics/pageviews/per-article/en.wikipedia/all-access/user/" + url.PathEscape(article)
			strength := growth(recent, base)
			if strength == 0 {
				l.Observations = slices.DeleteFunc(l.Observations, func(o Observation) bool {
					return o.Trait == t.ID && o.Source == wikimediaSource && o.URL == page
				})
				notes = append(notes, fmt.Sprintf("%s: %.0f readers a day, not growing", article, recent))
				continue
			}
			day := Day(now.AddDate(0, 0, -lagDays))
			if err := l.Add(Observation{Trait: t.ID, Source: wikimediaSource, URL: page, Published: day, Read: Day(now), Strength: strength,
				Claim: fmt.Sprintf("Readers of the encyclopedia article on this: %.0f a day in the last four weeks, %+.0f%% on the twelve weeks before.", recent, (recent/base-1)*100)}); err != nil {
				return added, notes, err
			}
			added++
		}
	}
	return added, notes, nil
}

func growth(recent, base float64) int {
	if recent < minDailyViews || base <= 0 {
		return 0
	}
	switch r := recent / base; {
	case r >= 1.5:
		return 3
	case r >= 1.2:
		return 2
	case r >= 1.05:
		return 1
	}
	return 0
}

// readers is the mean daily readership of an article lately and before.
func (g *Gatherer) readers(ctx context.Context, article string, now time.Time) (recent, base float64, err error) {
	end := now.UTC().AddDate(0, 0, -lagDays)
	start := end.AddDate(0, 0, 1-recentDays-baseDays)
	split := end.AddDate(0, 0, 1-recentDays).Format("20060102")
	addr := fmt.Sprintf("%s/en.wikipedia/all-access/user/%s/daily/%s/%s", g.Base, url.PathEscape(article), start.Format("20060102"), end.Format("20060102"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("User-Agent", g.Agent)
	select {
	case <-ctx.Done():
		return 0, 0, ctx.Err()
	case <-time.After(g.Pause):
	}
	res, err := g.Client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return 0, 0, errors.New("no figures under this title")
	case res.StatusCode != http.StatusOK:
		return 0, 0, fmt.Errorf("the source answered %d", res.StatusCode)
	}
	var body struct {
		Items []struct {
			Timestamp string  `json:"timestamp"`
			Views     float64 `json:"views"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return 0, 0, fmt.Errorf("the source's answer could not be read: %w", err)
	}
	for _, it := range body.Items {
		if it.Timestamp >= split {
			recent += it.Views / recentDays
		} else {
			base += it.Views / baseDays
		}
	}
	return recent, base, nil
}
