package httpapi

import (
	"embed"
	"io/fs"
	"net/http"
	"time"

	"log"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/config"
	"github.com/Dima201030/ligaBackend/internal/db"
	"github.com/Dima201030/ligaBackend/internal/files"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

//go:embed status.html
var statusFS embed.FS

// Server wires HTTP routes for the API.
type Server struct {
	router  chi.Router
	store   *db.Store
	cfg     config.Config
	limiter *auth.RateLimiter
	files   *files.DiskStore
}

// Options configures the HTTP server.
type Options struct {
	Store *db.Store
	Cfg   config.Config
	Files *files.DiskStore
}

// New creates an API server. store may be nil in unit tests (DB check → unknown).
func New(store *db.Store) *Server {
	return NewWithOptions(Options{Store: store, Cfg: config.Config{
		AppEnv: "development",
	}})
}

// NewWithOptions creates an API server with explicit configuration.
func NewWithOptions(opts Options) *Server {
	fileStore := opts.Files
	if fileStore == nil && opts.Cfg.UploadsDir != "" {
		fs, err := files.NewDiskStore(opts.Cfg.UploadsDir, opts.Cfg.MaxUploadBytes, opts.Cfg.AppEncryptionKey)
		if err != nil {
			log.Printf("uploads: disabled (%v)", err)
		} else {
			fileStore = fs
		}
	}
	s := &Server{
		router: chi.NewRouter(),
		store:  opts.Store,
		cfg:    opts.Cfg,
		// 20 failures / 15m per IP+email. Login only records failures (see handleLogin).
		limiter: auth.NewRateLimiter(20, 15*time.Minute),
		files:   fileStore,
	}
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Recoverer)
	s.router.Use(s.withSession)
	s.router.Use(s.withClub)

	s.router.Get("/api/health", s.handleHealth)
	s.router.Get("/status", s.handleStatus)

	s.router.Get("/api/clubs", s.handleListClubs)
	s.router.Get("/api/clubs/{slug}/courts", s.handleListPublicClubCourts)
	s.router.Get("/api/clubs/{slug}", s.handleGetClub)

	s.router.Route("/api/auth", func(r chi.Router) {
		r.Post("/register", s.handleRegister)
		r.Post("/login", s.handleLogin)
		// MP-182 IdP=A: pairly.space login — session for approved + pending.
		r.Post("/pairly-login", s.handlePairlyLogin)
		r.Post("/logout", s.handleLogout)
		r.Get("/confirm-email", s.handleConfirmEmail)
		r.Post("/confirm-email", s.handleConfirmEmail)
		r.Post("/resend-confirm", s.handleResendConfirm)
		r.Post("/forgot-password", s.handleForgotPassword)
		r.Get("/reset-password", s.handleResetPassword)
		r.Post("/reset-password", s.handleResetPassword)
		r.With(s.requireAuth).Post("/sso/issue", s.handleSSOIssue)
		r.Get("/sso/consume", s.handleSSOConsume)
		r.With(s.requireAuth).Get("/me", s.handleMe)
		r.With(s.requireAuth).Get("/me/identity-links", s.handleListMyIdentityLinks)
		r.With(s.requireAuth).Post("/me/identity-links", s.handleLinkMyIdentity)
		r.With(s.requireAuth, s.requireApproved).Patch("/me", s.handleUpdateMe)
		r.With(s.requireAuth, s.requireApproved).Get("/me/notifications", s.handleGetMyNotifications)
		r.With(s.requireAuth, s.requireApproved).Patch("/me/notifications", s.handleUpdateMyNotifications)
		r.With(s.requireAuth).Delete("/me", s.handleDeleteMe)
		r.With(s.requireAuth).Get("/me/consents", s.handleListMyConsents)
		r.With(s.requireAuth).Get("/me/clubs", s.handleMyClubs)
		r.With(s.requireAuth, s.requireApproved).Get("/me/registrations", s.handleMyRegistrations)
		r.With(s.requireAuth, s.requireApproved).Get("/me/matches", s.handleMyMatches)
	})

	s.router.Get("/api/tournaments", s.handleListPublicTournaments)
	s.router.Get("/api/tournaments/{slug}", s.handleGetPublicTournament)
	s.router.Get("/api/tournaments/{slug}/bracket", s.handleGetPublicBracket)
	s.router.Get("/api/tournaments/{slug}/matches", s.handleGetPublicTournamentMatches)
	s.router.Get("/api/tournaments/{slug}/teams", s.handleListPublicTeams)
	s.router.Get("/api/tournaments/{slug}/team-ties", s.handleListPublicTeamTies)
	s.router.Get("/api/tournaments/{slug}/matches/sync", s.handleSyncPublicTournamentMatches)
	s.router.Get("/api/tournaments/{slug}/matches/events", s.handleStreamPublicTournamentMatches)
	s.router.With(s.requireAuth, s.requireApproved, s.requireEmailVerified, s.requireProfileVerified).Post("/api/tournaments/{slug}/registrations", s.handleCreateRegistration)
	s.router.With(s.requireAuth, s.requireApproved).Delete("/api/tournaments/{slug}/registrations/me", s.handleCancelRegistration)

	s.router.Get("/api/players", s.handleListPublicPlayers)
	s.router.Get("/api/players/{slug}", s.handleGetPublicPlayer)
	s.router.Get("/api/players/{slug}/rating-events", s.handlePlayerRatingEvents)
	s.router.Get("/api/players/{slug}/matches", s.handlePublicPlayerMatches)
	s.router.Get("/api/rankings", s.handleListRankings)

	s.router.Get("/api/news", s.handleListPublicNews)
	s.router.Get("/api/news/{slug}", s.handleGetPublicNews)
	s.router.Get("/api/events", s.handleListPublicEvents)
	s.router.Get("/api/events/{slug}", s.handleGetPublicEvent)
	s.router.Get("/api/pages", s.handleListPages)
	s.router.Get("/api/pages/{slug}", s.handleGetPage)
	s.router.Get("/api/files/{id}", s.handleGetFile)

	s.router.Route("/api/organizer", func(r chi.Router) {
		r.Use(s.requireAuth)
		r.Use(s.requireOrganizer)

		// Tournament organizer scope: brackets, matches, players, seating.
		r.Get("/club", s.handleGetOrganizerClub)
		r.Get("/tournaments", s.handleListOrganizerTournaments)
		r.Post("/tournaments", s.handleCreateTournament)
		r.Get("/tournaments/{id}", s.handleGetOrganizerTournament)
		r.Patch("/tournaments/{id}", s.handleUpdateTournament)
		r.Delete("/tournaments/{id}", s.handleDeleteTournament)
		r.Post("/tournaments/{id}/visibility", s.handleSetTournamentVisibility)
		r.Put("/tournaments/{id}/places", s.handleSetTournamentPlaces)
		r.Post("/tournaments/{id}/registrations", s.handleOrganizerAddRegistration)
		r.Patch("/tournaments/{id}/registrations/{regId}", s.handleUpdateOrganizerRegistrationStatus)
		r.Delete("/tournaments/{id}/registrations/{regId}", s.handleHardRemoveOrganizerRegistration)
		r.Put("/tournaments/{id}/registrations/{regId}/pair", s.handleUpdateOrganizerRegistrationPair)
		r.Get("/tournaments/{id}/bracket", s.handleGetOrganizerBracket)
		r.Post("/tournaments/{id}/bracket/generate", s.handleGenerateBracket)
		r.Post("/tournaments/{id}/bracket/swap", s.handleSwapBracketSlots)
		r.Post("/tournaments/{id}/bracket/groups", s.handleReassignBracketGroups)
		r.Post("/tournaments/{id}/bracket/publish", s.handlePublishBracket)
		r.Post("/tournaments/{id}/bracket/sync-qualifiers", s.handleSyncBracketQualifiers)
		r.Post("/tournaments/{id}/bracket/playoff-slot", s.handleAssignPlayoffSlot)
		r.Get("/tournaments/{id}/matches", s.handleListOrganizerTournamentMatches)
		r.Get("/tournaments/{id}/matches/sync", s.handleSyncOrganizerTournamentMatches)
		r.Get("/tournaments/{id}/matches/events", s.handleStreamOrganizerTournamentMatches)
		r.Post("/tournaments/{id}/ratings/apply", s.handleApplyTournamentRatings)
		r.Get("/tournaments/{id}/teams", s.handleListOrganizerTeams)
		r.Post("/tournaments/{id}/teams", s.handleCreateTeam)
		r.Patch("/teams/{teamId}", s.handleUpdateTeam)
		r.Delete("/teams/{teamId}", s.handleDeleteTeam)
		r.Post("/teams/{teamId}/members", s.handleAddTeamMember)
		r.Delete("/teams/{teamId}/members/{playerId}", s.handleRemoveTeamMember)
		r.Get("/tournaments/{id}/team-ties", s.handleListOrganizerTeamTies)
		r.Post("/tournaments/{id}/team-ties/generate", s.handleGenerateTeamTies)
		r.Post("/tournaments/{id}/team-ties", s.handleCreateTeamTie)
		r.Delete("/tournaments/{id}/team-ties", s.handleResetTeamTies)
		r.Get("/team-ties/{tieId}", s.handleGetOrganizerTeamTie)
		r.Patch("/team-ties/{tieId}", s.handleUpdateTeamTieSchedule)
		r.Put("/team-ties/{tieId}/lineup", s.handleSaveTeamTieLineup)
		r.Put("/team-ties/{tieId}/pairings", s.handleSaveTeamTiePairings)
		r.Post("/team-ties/{tieId}/pairings/suggest", s.handleSuggestTeamTiePairings)
		r.Post("/team-ties/{tieId}/rubbers", s.handleAddTeamTieRubber)
		r.Post("/team-ties/{tieId}/lineup/publish", s.handlePublishTeamTieLineup)
		r.Post("/team-ties/{tieId}/lineup/unpublish", s.handleUnpublishTeamTieLineup)
		r.Get("/matches", s.handleListOrganizerMatches)
		r.Patch("/matches/{id}", s.handleUpdateMatchSchedule)
		r.Post("/matches/{id}/score", s.handleSubmitScore)
		r.Post("/matches/{id}/walkover", s.handleWalkover)
		r.Post("/matches/{id}/retire", s.handleRetireMatch)
		r.Post("/matches/{id}/disqualify", s.handleDisqualifyMatch)
		r.Post("/matches/{id}/cancel", s.handleCancelMatch)
		r.Get("/players", s.handleListOrganizerPlayers)
		r.Post("/players", s.handleCreatePlaceholderPlayer)
		r.Get("/players/placeholders", s.handleListPlaceholderPlayers)
		r.Patch("/players/{id}", s.handleUpdateOrganizerPlayer)
		r.Delete("/players/{id}", s.handleDeleteOrganizerPlayer)
		r.Post("/players/{id}/verify", s.handleConfirmPlayerVerification)
		r.Post("/players/{id}/merge", s.handleMergePlaceholderPlayer)
		// MP-182/MP-188: email-first identity lookup / link + ФИО conflict queue.
		// Firebase UID in links is audit/migration only; phone is hint-only (no automerge).
		r.Post("/identity/by-email", s.handleOrganizerIdentityByEmail)
		r.Post("/identity/link", s.handleOrganizerLinkIdentity)
		r.Post("/identity/phone-hint", s.handleOrganizerIdentityPhoneHint)
		r.Get("/identity/conflicts", s.handleListIdentityMergeConflicts)
		r.Post("/identity/conflicts", s.handleEnqueueIdentityMergeConflict)
		r.Post("/identity/conflicts/{id}/resolve", s.handleResolveIdentityMergeConflict)
		r.Post("/files", s.handleUploadFile)
		r.Post("/tournaments/{id}/cover", s.handleAttachTournamentCover)
		r.Delete("/tournaments/{id}/cover", s.handleClearTournamentCover)
		r.Post("/tournaments/{id}/images", s.handleUploadTournamentImage)
		r.Delete("/tournaments/{id}/images/{imageID}", s.handleDeleteTournamentImage)
		r.Post("/players/{id}/avatar", s.handleAttachPlayerAvatar)

		// Club content: club organizer (+ admin/super). Settings, courts, content, ratings, audit.
		r.Group(func(content chi.Router) {
			content.Use(s.requireClubContent)
			content.Patch("/club", s.handlePatchOrganizerClub)
			content.Get("/courts", s.handleListOrganizerCourts)
			content.Post("/courts", s.handleCreateOrganizerCourt)
			content.Patch("/courts/{id}", s.handlePatchOrganizerCourt)
			content.Delete("/courts/{id}", s.handleDeleteOrganizerCourt)
			content.Post("/ratings/manual", s.handleManualRating)
			content.Post("/ratings/snapshot", s.handleRatingSnapshot)
			content.Get("/news", s.handleListOrganizerNews)
			content.Post("/news", s.handleCreateNews)
			content.Patch("/news/{id}", s.handleUpdateNews)
			content.Get("/events", s.handleListOrganizerEvents)
			content.Post("/events", s.handleCreateEvent)
			content.Patch("/events/{id}", s.handleUpdateEvent)
			content.Put("/pages/{slug}", s.handleUpsertPage)
			content.Post("/news/{id}/cover", s.handleAttachNewsCover)
			content.Delete("/news/{id}/cover", s.handleClearNewsCover)
			content.Post("/news/{id}/images", s.handleUploadNewsImage)
			content.Delete("/news/{id}/images/{imageID}", s.handleDeleteNewsImage)
			content.Post("/events/{id}/cover", s.handleAttachEventCover)
			content.Get("/audit-logs", s.handleListOrganizerAuditLogs)
		})

		// People admin: users.role=owner / superadmin, or club_memberships.role=owner.
		r.Group(func(people chi.Router) {
			people.Use(s.requirePeopleAdmin)
			people.Post("/clubs", s.handleOnboardClub)
			people.Get("/members", s.handleListClubMembers)
			people.Post("/members", s.handleAddClubMember)
			people.Patch("/members/{id}", s.handlePatchClubMember)
			people.Get("/applications", s.handleListApplications)
			people.Post("/applications/{id}/approve", s.handleApproveApplication)
			people.Post("/applications/{id}/reject", s.handleRejectApplication)
		})

		// Superadmin only: analytics + destructive wipe.
		r.Group(func(super chi.Router) {
			super.Use(s.requireSuperadmin)
			super.Delete("/members/{id}", s.handleDeleteClubMember)
			super.Get("/analytics/summary", s.handleOrganizerAnalyticsSummary)
			super.Post("/tournaments/{id}/reset/bracket", s.handleResetTournamentBracket)
			super.Post("/tournaments/{id}/reset/matches", s.handleResetTournamentMatches)
			super.Post("/tournaments/{id}/reset/play", s.handleResetTournamentPlay)
		})
	})

	return s
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(statusFS, "status.html")
	if err != nil {
		http.Error(w, "status page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.router
}
