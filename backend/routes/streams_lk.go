package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/livekit/protocol/auth"

	"betelite-go/config"
	"betelite-go/ws"
)

// Talking to LiveKit's room service, so that ending a stream really ends it:
// the room is closed, which cuts off every viewer and the streamer's phone
// app (it stops recording the screen at once). Without this, the app kept
// sending the screen after the stream was ended somewhere else.

var lkHTTP = &http.Client{Timeout: 8 * time.Second}

func lkEnabled() bool {
	return config.Cfg.LiveKitAPIKey != "" && config.Cfg.LiveKitAPISecret != "" && config.Cfg.LiveKitURL != ""
}

// lkCall calls one RoomService method (Twirp JSON).
func lkCall(ctx context.Context, method string, grant *auth.VideoGrant, body, out any) error {
	token, err := auth.NewAccessToken(config.Cfg.LiveKitAPIKey, config.Cfg.LiveKitAPISecret).
		AddGrant(grant).SetValidFor(2 * time.Minute).ToJWT()
	if err != nil {
		return err
	}
	base := strings.Replace(strings.Replace(config.Cfg.LiveKitURL, "wss://", "https://", 1), "ws://", "http://", 1)
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(base, "/")+"/twirp/livekit.RoomService/"+method, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := lkHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 { // room already gone
		return nil
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("livekit %s: %s", method, res.Status)
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

// closeStreamRoom closes the stream's LiveKit room in the background.
func closeStreamRoom(id string) {
	if !lkEnabled() || id == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := lkCall(ctx, "DeleteRoom", &auth.VideoGrant{RoomCreate: true}, map[string]string{"room": id}, nil); err != nil {
			log.Printf("[STREAM] close room %s: %v", id, err)
		}
	}()
}

type lkParticipant struct {
	Identity string            `json:"identity"`
	Tracks   []json.RawMessage `json:"tracks"`
}

// hostSending reports whether the host (web page or phone app) is sending
// video or sound. ok=false when LiveKit couldn't be asked.
func hostSending(ctx context.Context, s *Stream) (sending, ok bool) {
	var out struct {
		Participants []lkParticipant `json:"participants"`
	}
	if err := lkCall(ctx, "ListParticipants", &auth.VideoGrant{RoomAdmin: true, Room: s.ID}, map[string]string{"room": s.ID}, &out); err != nil {
		return false, false
	}
	for _, p := range out.Participants {
		if (p.Identity == s.HostID || p.Identity == s.HostID+"#app") && len(p.Tracks) > 0 {
			return true, true
		}
	}
	return false, true
}

// endStream removes a stream, tells everyone, and closes its room.
func endStream(hub *ws.Hub, id string) bool {
	streamsMu.Lock()
	_, ok := streams[id]
	delete(streams, id)
	streamsMu.Unlock()
	if ok {
		ws.BroadcastEvent(hub, "stream_end", map[string]string{"id": id})
	}
	closeStreamRoom(id)
	return ok
}

// sweepStreams ends streams nobody is sending any more (the phone died, the
// browser tab was closed, the app was killed), so the Live list only shows
// real streams. It also closes rooms left over from before a server restart.
func sweepStreams(hub *ws.Hub) {
	if !lkEnabled() {
		return
	}
	// Streams live in memory, so after a restart any "stream_" room is an orphan
	// whose streamer would otherwise keep sending to nobody.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var out struct {
			Rooms []struct {
				Name string `json:"name"`
			} `json:"rooms"`
		}
		if err := lkCall(ctx, "ListRooms", &auth.VideoGrant{RoomList: true}, map[string]any{}, &out); err != nil {
			log.Printf("[STREAM] list rooms: %v", err)
			return
		}
		for _, r := range out.Rooms {
			streamsMu.RLock()
			_, live := streams[r.Name]
			streamsMu.RUnlock()
			if strings.HasPrefix(r.Name, "stream_") && !live {
				closeStreamRoom(r.Name)
			}
		}
	}()

	missing := map[string]int{}
	t := time.NewTicker(45 * time.Second)
	go func() {
		for range t.C {
			streamsMu.RLock()
			list := make([]*Stream, 0, len(streams))
			for _, s := range streams {
				list = append(list, s)
			}
			streamsMu.RUnlock()
			seen := map[string]bool{}
			for _, s := range list {
				seen[s.ID] = true
				if time.Since(s.StartedAt) < 3*time.Minute { // time to allow the camera / screen recording
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				sending, ok := hostSending(ctx, s)
				cancel()
				switch {
				case !ok: // couldn't ask LiveKit: leave it alone
				case sending:
					delete(missing, s.ID)
				default:
					missing[s.ID]++
					if missing[s.ID] >= 2 { // ~1.5 minutes with nothing coming in
						log.Printf("[STREAM] %s ended: host stopped sending", s.ID)
						endStream(hub, s.ID)
						delete(missing, s.ID)
					}
				}
			}
			for id := range missing {
				if !seen[id] {
					delete(missing, id)
				}
			}
		}
	}()
}
