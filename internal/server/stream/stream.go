package stream

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/FreekingDean/gojellyfin/internal/channels"
	"github.com/FreekingDean/gojellyfin/internal/filesystem"
	"github.com/FreekingDean/gojellyfin/internal/http/middleware"
	"github.com/FreekingDean/gojellyfin/internal/items"
	"github.com/FreekingDean/gojellyfin/internal/prank"
	"github.com/FreekingDean/gojellyfin/internal/reports"
	"github.com/FreekingDean/gojellyfin/internal/sessions"
	"github.com/FreekingDean/gojellyfin/internal/transcode"
)

const retryAfterSeconds = 10

var contentTypes = map[string]string{
	".mkv":  "video/x-matroska",
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".webm": "video/webm",
	".avi":  "video/x-msvideo",
	".mov":  "video/quicktime",
	".ts":   "video/mp2t",
	".mpg":  "video/mpeg",
	".mpeg": "video/mpeg",
	".mp3":  "audio/mpeg",
	".flac": "audio/flac",
	".m4a":  "audio/mp4",
	".m4b":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/opus",
	".wav":  "audio/wav",
	".wma":  "audio/x-ms-wma",
}

type Transcoder interface {
	Enabled() bool
	Open(ctx context.Context, spec transcode.Spec) (io.ReadCloser, error)
	Segment(ctx context.Context, segment transcode.Segment) (io.ReadCloser, error)
	Stall() time.Duration
}

type Reports interface {
	File(ctx context.Context, filing reports.Filing) error
}

type Channels interface {
	Channel(ctx context.Context, viewer items.Viewer, id uuid.UUID) (*channels.Channel, error)
	Schedule(ctx context.Context, channel *channels.Channel) (channels.Schedule, error)
	Now() time.Time
}

type Pranks interface {
	Swap(ctx context.Context, userID uuid.UUID, item *items.Item) (*items.Item, bool, error)
}

type Handler struct {
	pranks     Pranks
	channels   Channels
	sessions   *sessions.Service
	items      *items.Service
	files      *filesystem.Service
	transcoder Transcoder
	reports    Reports
	pictures   encodes
}

func New(
	sessions *sessions.Service,
	items *items.Service,
	files *filesystem.Service,
	transcoder Transcoder,
	reports *reports.Service,
	channels *channels.Service,
	pranks *prank.Service,
) *Handler {
	handler := &Handler{sessions: sessions, items: items, files: files, transcoder: transcoder, reports: reports}
	if channels != nil {
		handler.channels = channels
	}
	if pranks != nil {
		handler.pranks = pranks
	}

	return handler
}

func (h *Handler) broken(r *http.Request, source *items.MediaSource, served items.Playback, reason error) {
	ctx := context.WithoutCancel(r.Context())
	session, _ := h.sessions.ByToken(ctx, middleware.TokenFrom(r))
	if session != nil && session.PlaybackPlan != nil && session.PlannedSourceID != nil && *session.PlannedSourceID == source.ID {
		served.Reasons = session.PlaybackPlan.Reasons
	}

	attempt := reports.AttemptBy(session)
	attempt.Playback = &served
	attempt.StartTicks = startTicks(r)

	err := h.reports.File(ctx, reports.Filing{
		ItemID:  source.ItemID,
		FileID:  &source.ID,
		Kind:    reports.KindUnplayable,
		Origin:  reports.OriginPlayback,
		Note:    reason.Error(),
		Attempt: attempt,
	})
	if err != nil {
		log.Printf("failed to report %s as broken: %v", source.Path, err)
	}
}

func (h *Handler) Serve(w http.ResponseWriter, r *http.Request) {
	item, source, path, ok := h.item(w, r)
	if !ok {
		return
	}

	container := items.Container(source)
	requested := r.PathValue("container")
	if requested == "" || isStatic(r) || (strings.EqualFold(requested, container) && !converts(r, item, source)) {
		h.serveFile(w, r, source, path)
		return
	}

	if items.IsAudio(item) {
		if h.serveTranscode(w, r, source, path, requested) {
			return
		}
	} else if h.serveRemux(w, r, source, path) {
		return
	}

	unsupported(w, r, container, requested)
}

func (h *Handler) StopEncodings(w http.ResponseWriter, r *http.Request) {
	if !h.authenticated(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	h.pictures.stop(middleware.TokenFrom(r))

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ServeUniversal(w http.ResponseWriter, r *http.Request) {
	item, _, _, ok := h.item(w, r)
	if !ok {
		return
	}

	plan, err := h.items.SourceFor(r.Context(), item, universal(r))
	if errors.Is(err, items.ErrNoPlayable) {
		unsupported(w, r, "refused by every file", strings.Join(r.URL.Query()["container"], ","))
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	path, ok := h.resolve(w, r, plan.Source)
	if !ok {
		return
	}
	h.record(r, plan)

	if plan.Change == items.ChangeNone {
		h.serveFile(w, r, plan.Source, path)
		return
	}
	if h.serveTranscode(w, r, plan.Source, path, plan.Container) {
		return
	}

	unsupported(w, r, describe(items.Container(plan.Source), items.AudioCodec(plan.Source)), plan.Container)
}

func universal(r *http.Request) items.Capabilities {
	query := r.URL.Query()

	var can items.Capabilities
	for _, value := range query["container"] {
		for _, entry := range strings.Split(value, ",") {
			parts := strings.Split(strings.ToLower(strings.TrimSpace(entry)), "|")
			if parts[0] == "" {
				continue
			}

			can.Audio = append(can.Audio, items.Profile{Container: parts[0], AudioCodec: strings.Join(parts[1:], ",")})
		}
	}

	requested := strings.ToLower(strings.TrimSpace(query.Get("transcodingContainer")))
	if requested != "" && !strings.EqualFold(query.Get("transcodingProtocol"), "hls") {
		can.AudioEncodes = []string{requested}
	}

	return can
}

func (h *Handler) serveTranscode(w http.ResponseWriter, r *http.Request, source *items.MediaSource, path, container string) bool {
	if !h.transcoder.Enabled() || !transcode.Supported(container) {
		return false
	}

	return h.relay(w, r, source, transcode.Spec{
		Path:       path,
		Container:  strings.ToLower(container),
		Bitrate:    audioBitrate(r),
		StartTicks: startTicks(r),
	})
}

func (h *Handler) serveRemux(w http.ResponseWriter, r *http.Request, source *items.MediaSource, path string) bool {
	if !h.transcoder.Enabled() {
		return false
	}

	asked := strings.TrimSpace(r.URL.Query().Get("audioCodec"))
	container := r.PathValue("container")
	if !transcode.CarriesVideo(container) {
		container = transcode.VideoContainer
	}

	query := r.URL.Query()
	spec := transcode.Spec{
		Path:       path,
		Container:  strings.ToLower(container),
		Bitrate:    audioBitrate(r),
		StartTicks: startTicks(r),
		Video:      true,
		CopyAudio:  asked != "" && strings.EqualFold(asked, items.AudioCodec(source)),
		VideoCodec: strings.ToLower(strings.TrimSpace(query.Get("videoCodec"))),
	}
	if spec.VideoCodec != "" {
		spec.MaxHeight = maxHeight(r)
		spec.Transfer = items.HDRTransfer(source)
	}

	return h.relay(w, r, source, spec)
}

func converts(r *http.Request, item *items.Item, source *items.MediaSource) bool {
	query := r.URL.Query()
	if query.Get("videoCodec") != "" {
		return true
	}
	asked := strings.TrimSpace(query.Get("audioCodec"))

	return !items.IsAudio(item) && asked != "" && !strings.EqualFold(asked, items.AudioCodec(source))
}

func maxHeight(r *http.Request) int32 {
	height, err := strconv.ParseInt(r.URL.Query().Get("maxHeight"), 10, 32)
	if err != nil || height <= 0 {
		return transcode.MaxHeight
	}

	return int32(min(height, transcode.MaxHeight))
}

func (h *Handler) relay(w http.ResponseWriter, r *http.Request, source *items.MediaSource, spec transcode.Spec) bool {
	container := spec.Container

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	stop := func() {
		cancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
	}
	if spec.Video {
		defer h.pictures.begin(middleware.TokenFrom(r), stop)()
	}

	output, err := h.transcoder.Open(ctx, spec)
	if err != nil {
		log.Printf("failed to transcode %s to %s: %v", source.Path, container, err)
		if errors.Is(err, transcode.ErrBusy) {
			busy(w)

			return true
		}
		if !errors.Is(err, transcode.ErrNotAvailable) && r.Context().Err() == nil {
			h.broken(r, source, encoded(r, source, spec), err)
		}

		return false
	}

	w.Header().Set("Content-Type", transcode.ContentType(container))
	w.Header().Set("Accept-Ranges", "none")
	w.WriteHeader(http.StatusOK)

	kill := func() {
		log.Printf("transcode of %s moved nothing in %s", source.Path, h.transcoder.Stall())
		stop()
	}

	stalling := transcode.UntilStalled(ctx, output, h.transcoder.Stall(), kill)
	relayed, err := transcode.Relay(w, stalling)
	if closed := output.Close(); err == nil {
		err = closed
	}
	if err != nil {
		log.Printf("transcode of %s to %s stopped after %d bytes: %v", source.Path, container, relayed, err)
		if errors.Is(err, transcode.ErrExited) && ctx.Err() == nil {
			h.broken(r, source, encoded(r, source, spec), err)
		}
		panic(http.ErrAbortHandler)
	}

	return true
}

func whole(source *items.MediaSource) items.Playback {
	return items.Playback{
		Direct:      true,
		VideoDirect: true,
		AudioDirect: true,
		Container:   items.Container(source),
		VideoCodec:  items.VideoCodec(source),
		AudioCodec:  items.AudioCodec(source),
	}
}

func encoded(r *http.Request, source *items.MediaSource, spec transcode.Spec) items.Playback {
	served := items.Playback{
		VideoDirect: spec.VideoCodec == "",
		AudioDirect: spec.CopyAudio,
		Container:   spec.Container,
		VideoCodec:  spec.VideoCodec,
		AudioCodec:  strings.ToLower(strings.TrimSpace(r.URL.Query().Get("audioCodec"))),
	}
	if spec.Video && served.VideoDirect {
		served.VideoCodec = items.VideoCodec(source)
	}
	if served.AudioDirect || served.AudioCodec == "" && spec.Video {
		served.AudioCodec = items.AudioCodec(source)
	}

	return served
}

func audioBitrate(r *http.Request) int32 {
	query := r.URL.Query()
	for _, name := range []string{"audioBitRate", "maxStreamingBitrate"} {
		if bitrate, err := strconv.ParseInt(query.Get(name), 10, 32); err == nil && bitrate > 0 {
			return int32(bitrate)
		}
	}

	return 0
}

func startTicks(r *http.Request) int64 {
	ticks, err := strconv.ParseInt(r.URL.Query().Get("startTimeTicks"), 10, 64)
	if err != nil || ticks < 0 {
		return 0
	}

	return ticks
}

func fromTicks(r *http.Request) int64 {
	ticks, err := strconv.ParseInt(r.URL.Query().Get("fromTicks"), 10, 64)
	if err != nil || ticks < 0 {
		return 0
	}

	return ticks
}

func busy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	http.Error(w, "every transcoder is busy", http.StatusServiceUnavailable)
}

func unsupported(w http.ResponseWriter, r *http.Request, source, requested string) {
	log.Printf("no direct play for %s: the source is %s, the client accepts %s", r.URL.Path, source, requested)
	http.Error(w, "no direct play: the source is "+source, http.StatusUnsupportedMediaType)
}

func (h *Handler) item(w http.ResponseWriter, r *http.Request) (*items.Item, *items.MediaSource, string, bool) {
	session, err := h.sessions.ByToken(r.Context(), middleware.TokenFrom(r))
	if middleware.TokenFrom(r) == "" || err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return nil, nil, "", false
	}

	id, err := uuid.Parse(r.PathValue("itemId"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return nil, nil, "", false
	}

	item, err := h.items.ItemByID(r.Context(), items.Everyone, id)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil, nil, "", false
	}

	item, err = h.standIn(r.Context(), session, item)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return nil, nil, "", false
	}

	sources, err := h.items.MediaSources(r.Context(), item.ID)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return nil, nil, "", false
	}

	source := sourceNamed(r.URL.Query().Get("mediaSourceId"), item.ID, session.PlannedSourceID, sources)
	if source == nil {
		w.WriteHeader(http.StatusNotFound)
		return nil, nil, "", false
	}

	path, ok := h.resolve(w, r, source)
	if !ok {
		return nil, nil, "", false
	}

	return item, source, path, true
}

func sourceNamed(asked string, itemID uuid.UUID, planned *uuid.UUID, sources []*items.MediaSource) *items.MediaSource {
	id, err := uuid.Parse(asked)
	if err != nil {
		return items.BestSource(sources)
	}
	if id == itemID {
		if source := sourceByID(planned, sources); source != nil {
			return source
		}

		return items.BestSource(sources)
	}

	return sourceByID(&id, sources)
}

func sourceByID(id *uuid.UUID, sources []*items.MediaSource) *items.MediaSource {
	for _, candidate := range sources {
		if id != nil && candidate.ID == *id {
			return candidate
		}
	}

	return nil
}

func (h *Handler) standIn(ctx context.Context, session *sessions.Session, item *items.Item) (*items.Item, error) {
	if h.pranks == nil || session.UserID == nil {
		return item, nil
	}

	played, _, err := h.pranks.Swap(ctx, *session.UserID, item)

	return played, err
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request, source *items.MediaSource) (string, bool) {
	path, err := h.files.Resolve(source.Path)
	if err != nil {
		log.Printf("refusing %s: %q is outside the directories this server serves", r.URL.Path, source.Path)
		w.WriteHeader(http.StatusNotFound)

		return "", false
	}

	return path, true
}

func (h *Handler) record(r *http.Request, plan items.Plan) {
	session, err := h.sessions.ByToken(r.Context(), middleware.TokenFrom(r))
	if err != nil {
		return
	}
	if err := h.sessions.Planned(r.Context(), session.ID, plan.Source.ID, plan.Playback()); err != nil {
		log.Printf("failed to record how %s is served: %v", plan.Source.ID, err)
	}
}

func (h *Handler) authenticated(r *http.Request) bool {
	token := middleware.TokenFrom(r)
	if token == "" {
		return false
	}
	_, err := h.sessions.ByToken(r.Context(), token)

	return err == nil
}

func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, source *items.MediaSource, path string) {
	file, err := os.Open(path)
	if err != nil {
		h.broken(r, source, whole(source), err)
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if contentType, ok := contentTypes[strings.ToLower(filepath.Ext(path))]; ok {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Accept-Ranges", "bytes")

	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), file)
}

func describe(container, codec string) string {
	if codec == "" {
		return container
	}

	return container + "|" + codec
}

func isStatic(r *http.Request) bool {
	value, err := strconv.ParseBool(r.URL.Query().Get("static"))

	return err == nil && value
}
