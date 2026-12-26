package api

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"doodlequest/internal/expression"
	"doodlequest/internal/model"
)

const FeedCardSchemaVersion = 1

type feedCreator struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	AvatarURL   string `json:"avatar_url,omitempty"`
}

type feedPreview struct {
	PosterURL     string  `json:"poster_url,omitempty"`
	ClipURL       string  `json:"clip_url,omitempty"`
	Aspect        float64 `json:"aspect,omitempty"`
	DurationMS    int     `json:"duration_ms,omitempty"`
	DominantColor string  `json:"dominant_color,omitempty"`
	Status        string  `json:"status"`
}

// safeFeedPreview publishes only version-matched, approved media metadata.
// Unapproved, stale or incomplete records must not leak preview URLs in cards.
func safeFeedPreview(game *model.Game, version int) feedPreview {
	pending := feedPreview{Status: "pending"}
	if game == nil || version < 1 || game.Preview == nil || game.Preview.Version != version {
		return pending
	}
	m := game.Preview
	switch m.Status {
	case "ready":
		if strings.TrimSpace(m.PosterURL) == "" || strings.TrimSpace(m.ClipURL) == "" ||
			m.DurationMS <= 0 || m.DurationMS > 10000 {
			return pending
		}
		return feedPreview{Status: "ready", PosterURL: m.PosterURL, ClipURL: m.ClipURL,
			Aspect: m.Aspect, DurationMS: m.DurationMS, DominantColor: m.DominantColor}
	case "failed":
		if strings.TrimSpace(m.PosterURL) == "" {
			return pending
		}
		return feedPreview{Status: "failed", PosterURL: m.PosterURL,
			Aspect: m.Aspect, DominantColor: m.DominantColor}
	default:
		return pending
	}
}

type feedCardStats struct {
	Likes       int `json:"likes,omitempty"`
	Comments    int `json:"comments,omitempty"`
	PlayStarts  int `json:"play_starts,omitempty"`
	Completions int `json:"completions,omitempty"`
	Replays     int `json:"replays,omitempty"`
	Shares      int `json:"shares,omitempty"`
}

type feedCardViewer struct {
	Liked     bool `json:"liked"`
	Saved     bool `json:"saved"`
	Following bool `json:"following"`
}

type feedCardPackage struct {
	URL               string `json:"url"`
	MinRuntimeVersion string `json:"min_runtime_version"`
}

type feedExpressionClaim struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

type feedPlayableExpression struct {
	SourceType           string                `json:"source_type"`
	SourceVisibility     string                `json:"source_visibility"`
	Intent               string                `json:"intent,omitempty"`
	ChosenInterpretation string                `json:"chosen_interpretation,omitempty"`
	Preserved            []feedExpressionClaim `json:"preserved,omitempty"`
	Invented             []feedExpressionClaim `json:"invented,omitempty"`
	Uncertain            []feedExpressionClaim `json:"uncertain,omitempty"`
	ParentGameID         string                `json:"parent_game_id,omitempty"`
	ParentVersion        int                   `json:"parent_version,omitempty"`
}

// publicFeedExpression is an explicit, redacted projection. Source references,
// hashes, evidence coordinates, and owner identifiers never leave the backend.
func publicFeedExpression(doc *expression.Document, gameOwnerID string) *feedPlayableExpression {
	if doc == nil || gameOwnerID == "" || doc.Creator.OwnerID != gameOwnerID || !doc.Creator.Consent || doc.Creator.Visibility != expression.VisibilityPublic || doc.Status != expression.StatusReady {
		return nil
	}
	project := func(claims []expression.Claim) []feedExpressionClaim {
		out := make([]feedExpressionClaim, 0, len(claims))
		for _, claim := range claims {
			out = append(out, feedExpressionClaim{Text: claim.Text, Confidence: claim.Confidence})
		}
		return out
	}
	return &feedPlayableExpression{
		SourceType:           doc.Source.Type,
		SourceVisibility:     string(doc.Creator.Visibility),
		Intent:               doc.Intent,
		ChosenInterpretation: doc.ChosenInterpretation,
		Preserved:            project(doc.Interpretation.Preserved),
		Invented:             project(doc.Interpretation.Invented),
		Uncertain:            project(doc.Interpretation.Uncertain),
		ParentGameID:         doc.Lineage.ParentGameID,
		ParentVersion:        doc.Lineage.ParentVersion,
	}
}

// feedRemixOf credits the game a remix was made from. It is present only
// while the viewer could still open that game.
type feedRemixOf struct {
	GameID  string      `json:"game_id"`
	Title   string      `json:"title"`
	Creator feedCreator `json:"creator"`
}

type feedCard struct {
	GameID             string                  `json:"game_id"`
	Version            string                  `json:"version,omitempty"`
	Title              string                  `json:"title"`
	Orientation        string                  `json:"orientation"`
	Caption            string                  `json:"caption,omitempty"`
	Idea               string                  `json:"idea,omitempty"`
	Topics             []string                `json:"topics,omitempty"`
	Creator            feedCreator             `json:"creator"`
	Preview            feedPreview             `json:"preview"`
	Stats              *feedCardStats          `json:"stats,omitempty"`
	Viewer             feedCardViewer          `json:"viewer"`
	Package            feedCardPackage         `json:"package"`
	PlayableExpression *feedPlayableExpression `json:"playable_expression,omitempty"`
	RemixOf            *feedRemixOf            `json:"remix_of,omitempty"`
	// Comic tells the game's story in panels (see comic.go).
	Comic *comicView `json:"comic,omitempty"`
}

// buildFeedCards creates the additive, versioned lightweight card view without
// changing the legacy games payload or feed ranking/cursor behavior.
func (s *Server) buildFeedCards(ctx context.Context, games []*model.Game, viewer string, followed map[string]bool) ([]feedCard, error) {
	saved := map[string]bool{}
	liked := map[string]bool{}
	likes := map[string]int{}
	eventStats := map[string]feedCardStats{}
	profiles := map[string]creatorProfile{}
	gameIDs := make([]string, 0, len(games))
	hasRemix := false
	for _, game := range games {
		if game != nil {
			gameIDs = append(gameIDs, game.ID)
			hasRemix = hasRemix || game.RemixParentID != ""
		}
	}

	s.socialMu.RLock()
	for id, profile := range s.profiles {
		profiles[id] = profile
	}
	for gameID, users := range s.reactions {
		likes[gameID] = len(users)
		if reaction, ok := users[viewer]; ok && reaction != "" {
			liked[gameID] = true
		}
	}
	for gameID, isSaved := range s.saves[viewer] {
		if isSaved {
			saved[gameID] = true
		}
	}
	events := append([]socialEvent(nil), s.events...)
	s.socialMu.RUnlock()

	if s.socialGraph != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if viewer != "" {
			ids, err := s.socialGraph.ListSavedGames(dbCtx, viewer)
			if err != nil {
				cancel()
				return nil, err
			}
			saved = make(map[string]bool, len(ids))
			for _, id := range ids {
				saved[id] = true
			}
		}
		counts, viewerReactions, err := s.socialGraph.ListReactionSummary(dbCtx, viewer, gameIDs)
		cancel()
		if err != nil {
			return nil, err
		}
		likes = counts
		liked = map[string]bool{}
		for gameID, reaction := range viewerReactions {
			if reaction != "" {
				liked[gameID] = true
			}
		}
	}

	comments, err := s.commentCounts(ctx, gameIDs)
	if err != nil {
		return nil, err
	}
	var blocked map[string]bool
	if hasRemix {
		if blocked, err = s.blockedCreatorIDs(ctx, viewer); err != nil {
			return nil, err
		}
	}

	for _, event := range events {
		stats := eventStats[event.GameID]
		switch event.Kind {
		case "play_start":
			stats.PlayStarts++
		case "completion":
			stats.Completions++
		case "replay":
			stats.Replays++
		case "share":
			stats.Shares++
		}
		eventStats[event.GameID] = stats
	}

	cards := make([]feedCard, 0, len(games))
	for _, game := range games {
		if game == nil {
			continue
		}
		version := ""
		if currentVersion := publishedGameVersion(game); currentVersion > 0 {
			version = strconv.Itoa(currentVersion)
		}
		stats := eventStats[game.ID]
		stats.Likes = likes[game.ID]
		stats.Comments = comments[game.ID]
		var statsPtr *feedCardStats
		if stats.Likes > 0 || stats.Comments > 0 || stats.PlayStarts > 0 || stats.Completions > 0 || stats.Replays > 0 || stats.Shares > 0 {
			statsPtr = &stats
		}
		preview := safeFeedPreview(game, publishedGameVersion(game))
		var remixOf *feedRemixOf
		if game.RemixParentID != "" {
			if parent, ok := s.store.GetGame(game.RemixParentID); ok && socialGamePubliclyAvailable(parent) && !blocked[parent.OwnerID] {
				remixOf = &feedRemixOf{GameID: parent.ID, Title: parent.Title,
					Creator: feedCreator{ID: parent.OwnerID, DisplayName: profiles[parent.OwnerID].DisplayName, AvatarURL: profiles[parent.OwnerID].AvatarURL}}
			}
		}
		cards = append(cards, feedCard{
			GameID:             game.ID,
			PlayableExpression: publicFeedExpression(game.PlayableExpression, game.OwnerID),
			Version:            version,
			Title:              game.Title,
			Orientation:        publishedOrientation(game),
			Caption:            game.Caption,
			Idea:               game.Idea,
			Topics:             append([]string(nil), game.Topics...),
			Creator:            feedCreator{ID: game.OwnerID, DisplayName: profiles[game.OwnerID].DisplayName, AvatarURL: profiles[game.OwnerID].AvatarURL},
			RemixOf:            remixOf,
			// Preview metadata comes only from a matching published
			// version's stored preview; otherwise the card stays
			// pending rather than inventing a URL or metrics.
			Preview: preview,
			Comic:   s.publicComic(game, preview),
			Stats:   statsPtr,
			Viewer: feedCardViewer{
				Liked:     liked[game.ID],
				Saved:     saved[game.ID],
				Following: followed[game.OwnerID],
			},
			Package: feedCardPackage{
				URL:               "/v1/games/" + url.PathEscape(game.ID) + "/package",
				MinRuntimeVersion: MinRuntimeVersion,
			},
		})
	}
	return cards, nil
}
