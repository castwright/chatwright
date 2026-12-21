package twitchevents

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/castwright/chatwright/internal/app"
)

// Polls and predictions (#110 step 9): one line when one starts, and one
// when it ends (and when a prediction locks). They're Chatwright's own
// kinds, not forwarded to Castwright. Progress isn't shown.

// poll is channel.poll.begin and .end v1. An end comes twice for one poll:
// completed or terminated, then archived a little later. Only the first
// shows.
func (c *Client) poll(w want, id string, ended bool, raw json.RawMessage) {
	var e struct {
		Title   string `json:"title"`
		Status  string `json:"status"`
		Choices []struct {
			Title string `json:"title"`
			Votes int64  `json:"votes"`
		} `json:"choices"`
		StartedAt string `json:"started_at"`
		EndedAt   string `json:"ended_at"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("poll event: " + err.Error())
		return
	}
	var text, at string
	if !ended {
		titles := make([]string, len(e.Choices))
		for i, ch := range e.Choices {
			titles[i] = ch.Title
		}
		text, at = joinTitle("Poll: ", e.Title, strings.Join(titles, " / ")), e.StartedAt
	} else {
		if e.Status != "completed" && e.Status != "terminated" {
			return // archived, or something new
		}
		var top int64
		var won []string
		for _, ch := range e.Choices {
			switch {
			case ch.Votes > top:
				top, won = ch.Votes, []string{ch.Title}
			case ch.Votes == top && top > 0:
				won = append(won, ch.Title)
			}
		}
		result := "no votes"
		switch {
		case len(won) == 1:
			result = fmt.Sprintf("%s won with %s", won[0], plural(top, "vote"))
		case len(won) > 1:
			result = fmt.Sprintf("%s tied with %s", andList(won), plural(top, "vote"))
		}
		text, at = joinTitle("Poll ended: ", e.Title, result), e.EndedAt
	}
	c.publish(w, "tw:es:"+id, app.Author{Name: "Poll", Roles: []string{}}, text, app.Event{
		PlatformID: id, At: c.at(at), Platform: "twitch", Kind: app.KindPoll,
	})
}

// prediction is channel.prediction.begin, .lock and .end v1.
func (c *Client) prediction(w want, id, phase string, raw json.RawMessage) {
	var e struct {
		Title    string `json:"title"`
		Status   string `json:"status"`
		Winner   string `json:"winning_outcome_id"`
		Outcomes []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"outcomes"`
		StartedAt string `json:"started_at"`
		LockedAt  string `json:"locked_at"`
		EndedAt   string `json:"ended_at"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("prediction event: " + err.Error())
		return
	}
	var text, at string
	switch phase {
	case "begin":
		titles := make([]string, len(e.Outcomes))
		for i, o := range e.Outcomes {
			titles[i] = o.Title
		}
		text, at = joinTitle("Prediction: ", e.Title, strings.Join(titles, " / ")), e.StartedAt
	case "lock":
		text, at = "Prediction locked: "+e.Title, e.LockedAt
	default:
		at = e.EndedAt
		text = "Prediction ended: " + e.Title
		if e.Status == "canceled" {
			text = "Prediction canceled: " + e.Title
			break
		}
		for _, o := range e.Outcomes {
			if o.ID != "" && o.ID == e.Winner {
				text = joinTitle("Prediction ended: ", e.Title, o.Title+" won")
			}
		}
	}
	c.publish(w, "tw:es:"+id, app.Author{Name: "Prediction", Roles: []string{}}, text, app.Event{
		PlatformID: id, At: c.at(at), Platform: "twitch", Kind: app.KindPrediction,
	})
}

// joinTitle is "<lead><title> — <rest>", without the dash when rest is empty.
func joinTitle(lead, title, rest string) string {
	if rest == "" {
		return lead + title
	}
	return lead + title + " — " + rest
}

func plural(n int64, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// andList is "A and B", "A, B and C".
func andList(l []string) string {
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}
