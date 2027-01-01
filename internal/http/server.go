package httpapi

import (
	"embed"
	"io/fs"
	"net/http"
	"time"

	"log"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/capabilities"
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
	s.router.Get("/api/switches/state", s.handleSwitchState)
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
	s.router.Get("/api/tournaments/media", s.handlePublicTournamentMedia)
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

		// Capability editor is not a toggle: only the bound owner account.
		r.With(s.requireAdminTab).Get("/capabilities", s.handleCapabilityCatalog)
		r.With(s.requireAdminTab).Get("/players/{id}/capabilities", s.handleGetPlayerCapabilities)
		r.With(s.requireAdminTab).Put("/players/{id}/capabilities", s.handlePutPlayerCapabilities)
		r.Get("/switches", s.handleGetAdminSwitches)
		r.Put("/switches", s.handlePutAdminSwitch)

		r.Group(func(r chi.Router) {
			r.Use(s.requireOrganizer)
			r.Use(s.requireAdminTab)

			r.Get("/club", s.handleGetOrganizerClub)
			r.With(s.requireCapability(capabilities.Tournaments)).Get("/tournaments", s.handleListOrganizerTournaments)
			r.With(s.requireCapability(capabilities.Tournaments)).Post("/tournaments", s.handleCreateTournament)
			r.With(s.requireCapability(capabilities.Tournaments)).Get("/tournaments/{id}", s.handleGetOrganizerTournament)
			r.With(s.requireCapability(capabilities.Tournaments)).Patch("/tournaments/{id}", s.handleUpdateTournament)
			r.With(s.requireCapability(capabilities.Tournaments)).Delete("/tournaments/{id}", s.handleDeleteTournament)
			r.With(s.requireCapability(capabilities.Tournaments)).Post("/tournaments/{id}/visibility", s.handleSetTournamentVisibility)
			r.With(s.requireCapability(capabilities.Tournaments)).Put("/tournaments/{id}/places", s.handleSetTournamentPlaces)
			r.With(s.requireCapability(capabilities.Registrations)).Post("/tournaments/{id}/registrations", s.handleOrganizerAddRegistration)
			r.With(s.requireCapability(capabilities.Registrations)).Patch("/tournaments/{id}/registrations/{regId}", s.handleUpdateOrganizerRegistrationStatus)
			r.With(s.requireCapability(capabilities.Registrations)).Delete("/tournaments/{id}/registrations/{regId}", s.handleHardRemoveOrganizerRegistration)
			r.With(s.requireCapability(capabilities.Registrations)).Put("/tournaments/{id}/registrations/{regId}/pair", s.handleUpdateOrganizerRegistrationPair)
			r.With(s.requireCapability(capabilities.Brackets)).Get("/tournaments/{id}/bracket", s.handleGetOrganizerBracket)
			r.With(s.requireCapability(capabilities.Brackets)).Post("/tournaments/{id}/bracket/generate", s.handleGenerateBracket)
			r.With(s.requireCapability(capabilities.Brackets)).Post("/tournaments/{id}/bracket/swap", s.handleSwapBracketSlots)
			r.With(s.requireCapability(capabilities.Brackets)).Post("/tournaments/{id}/bracket/groups", s.handleReassignBracketGroups)
			r.With(s.requireCapability(capabilities.Brackets)).Post("/tournaments/{id}/bracket/publish", s.handlePublishBracket)
			r.With(s.requireCapability(capabilities.Brackets)).Post("/tournaments/{id}/bracket/sync-qualifiers", s.handleSyncBracketQualifiers)
			r.With(s.requireCapability(capabilities.Brackets)).Post("/tournaments/{id}/bracket/playoff-slot", s.handleAssignPlayoffSlot)
			r.With(s.requireCapability(capabilities.Scores)).Get("/tournaments/{id}/matches", s.handleListOrganizerTournamentMatches)
			r.With(s.requireCapability(capabilities.Scores)).Get("/tournaments/{id}/matches/sync", s.handleSyncOrganizerTournamentMatches)
			r.With(s.requireCapability(capabilities.Scores)).Get("/tournaments/{id}/matches/events", s.handleStreamOrganizerTournamentMatches)
			r.With(s.requireCapability(capabilities.Ratings)).Post("/tournaments/{id}/ratings/apply", s.handleApplyTournamentRatings)
			r.With(s.requireCapability(capabilities.Teams)).Get("/tournaments/{id}/teams", s.handleListOrganizerTeams)
			r.With(s.requireCapability(capabilities.Teams)).Post("/tournaments/{id}/teams", s.handleCreateTeam)
			r.With(s.requireCapability(capabilities.Teams)).Patch("/teams/{teamId}", s.handleUpdateTeam)
			r.With(s.requireCapability(capabilities.Teams)).Delete("/teams/{teamId}", s.handleDeleteTeam)
			r.With(s.requireCapability(capabilities.Teams)).Post("/teams/{teamId}/members", s.handleAddTeamMember)
			r.With(s.requireCapability(capabilities.Teams)).Delete("/teams/{teamId}/members/{playerId}", s.handleRemoveTeamMember)
			r.With(s.requireCapability(capabilities.Teams)).Get("/tournaments/{id}/team-ties", s.handleListOrganizerTeamTies)
			r.With(s.requireCapability(capabilities.Teams)).Post("/tournaments/{id}/team-ties/generate", s.handleGenerateTeamTies)
			r.With(s.requireCapability(capabilities.Teams)).Post("/tournaments/{id}/team-ties", s.handleCreateTeamTie)
			r.With(s.requireCapability(capabilities.Teams)).Delete("/tournaments/{id}/team-ties", s.handleResetTeamTies)
			r.With(s.requireCapability(capabilities.Teams)).Get("/team-ties/{tieId}", s.handleGetOrganizerTeamTie)
			r.With(s.requireCapability(capabilities.Teams)).Patch("/team-ties/{tieId}", s.handleUpdateTeamTieSchedule)
			r.With(s.requireCapability(capabilities.Teams)).Put("/team-ties/{tieId}/lineup", s.handleSaveTeamTieLineup)
			r.With(s.requireCapability(capabilities.Teams)).Put("/team-ties/{tieId}/pairings", s.handleSaveTeamTiePairings)
			r.With(s.requireCapability(capabilities.Teams)).Post("/team-ties/{tieId}/pairings/suggest", s.handleSuggestTeamTiePairings)
			r.With(s.requireCapability(capabilities.Teams)).Post("/team-ties/{tieId}/rubbers", s.handleAddTeamTieRubber)
			r.With(s.requireCapability(capabilities.Teams)).Post("/team-ties/{tieId}/lineup/publish", s.handlePublishTeamTieLineup)
			r.With(s.requireCapability(capabilities.Teams)).Post("/team-ties/{tieId}/lineup/unpublish", s.handleUnpublishTeamTieLineup)
			r.With(s.requireCapability(capabilities.Scores)).Get("/matches", s.handleListOrganizerMatches)
			r.With(s.requireCapability(capabilities.Scores)).Patch("/matches/{id}", s.handleUpdateMatchSchedule)
			r.With(s.requireCapability(capabilities.Scores)).Post("/matches/{id}/score", s.handleSubmitScore)
			r.With(s.requireCapability(capabilities.Scores)).Post("/matches/{id}/walkover", s.handleWalkover)
			r.With(s.requireCapability(capabilities.Scores)).Post("/matches/{id}/retire", s.handleRetireMatch)
			r.With(s.requireCapability(capabilities.Scores)).Post("/matches/{id}/disqualify", s.handleDisqualifyMatch)
			r.With(s.requireCapability(capabilities.Scores)).Post("/matches/{id}/cancel", s.handleCancelMatch)
			r.With(s.requireCapability(capabilities.Players)).Get("/players", s.handleListOrganizerPlayers)
			r.With(s.requireCapability(capabilities.Players)).Post("/players", s.handleCreatePlaceholderPlayer)
			r.With(s.requireCapability(capabilities.Players)).Get("/players/placeholders", s.handleListPlaceholderPlayers)
			r.With(s.requireCapability(capabilities.Players)).Patch("/players/{id}", s.handleUpdateOrganizerPlayer)
			r.With(s.requireCapability(capabilities.Wipe)).Delete("/players/{id}", s.handleDeleteOrganizerPlayer)
			r.With(s.requireCapability(capabilities.Players)).Post("/players/{id}/verify", s.handleConfirmPlayerVerification)
			r.With(s.requireCapability(capabilities.Players)).Post("/players/{id}/merge", s.handleMergePlaceholderPlayer)
			r.With(s.requireCapability(capabilities.Identity)).Post("/identity/by-email", s.handleOrganizerIdentityByEmail)
			r.With(s.requireCapability(capabilities.Identity)).Post("/identity/link", s.handleOrganizerLinkIdentity)
			r.With(s.requireCapability(capabilities.Identity)).Post("/identity/phone-hint", s.handleOrganizerIdentityPhoneHint)
			r.With(s.requireCapability(capabilities.Identity)).Get("/identity/conflicts", s.handleListIdentityMergeConflicts)
			r.With(s.requireCapability(capabilities.Identity)).Post("/identity/conflicts", s.handleEnqueueIdentityMergeConflict)
			r.With(s.requireCapability(capabilities.Identity)).Post("/identity/conflicts/{id}/resolve", s.handleResolveIdentityMergeConflict)
			r.With(s.requireCapability(capabilities.Files)).Post("/files", s.handleUploadFile)
			r.With(s.requireCapability(capabilities.Files)).Post("/tournaments/{id}/cover", s.handleAttachTournamentCover)
			r.With(s.requireCapability(capabilities.Files)).Delete("/tournaments/{id}/cover", s.handleClearTournamentCover)
			r.With(s.requireCapability(capabilities.Files)).Post("/tournaments/{id}/images", s.handleUploadTournamentImage)
			r.With(s.requireCapability(capabilities.Files)).Delete("/tournaments/{id}/images/{imageID}", s.handleDeleteTournamentImage)
			r.With(s.requireCapability(capabilities.Players)).Post("/players/{id}/avatar", s.handleAttachPlayerAvatar)

			r.With(s.requireCapability(capabilities.ClubSettings)).Patch("/club", s.handlePatchOrganizerClub)
			r.With(s.requireCapability(capabilities.ClubSettings)).Get("/courts", s.handleListOrganizerCourts)
			r.With(s.requireCapability(capabilities.ClubSettings)).Post("/courts", s.handleCreateOrganizerCourt)
			r.With(s.requireCapability(capabilities.ClubSettings)).Patch("/courts/{id}", s.handlePatchOrganizerCourt)
			r.With(s.requireCapability(capabilities.ClubSettings)).Delete("/courts/{id}", s.handleDeleteOrganizerCourt)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/ratings/manual", s.handleManualRating)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/ratings/snapshot", s.handleRatingSnapshot)
			r.With(s.requireCapability(capabilities.ClubContent)).Get("/news", s.handleListOrganizerNews)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/news", s.handleCreateNews)
			r.With(s.requireCapability(capabilities.ClubContent)).Patch("/news/{id}", s.handleUpdateNews)
			r.With(s.requireCapability(capabilities.ClubContent)).Get("/events", s.handleListOrganizerEvents)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/events", s.handleCreateEvent)
			r.With(s.requireCapability(capabilities.ClubContent)).Patch("/events/{id}", s.handleUpdateEvent)
			r.With(s.requireCapability(capabilities.ClubContent)).Put("/pages/{slug}", s.handleUpsertPage)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/news/{id}/cover", s.handleAttachNewsCover)
			r.With(s.requireCapability(capabilities.ClubContent)).Delete("/news/{id}/cover", s.handleClearNewsCover)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/news/{id}/images", s.handleUploadNewsImage)
			r.With(s.requireCapability(capabilities.ClubContent)).Delete("/news/{id}/images/{imageID}", s.handleDeleteNewsImage)
			r.With(s.requireCapability(capabilities.ClubContent)).Post("/events/{id}/cover", s.handleAttachEventCover)
			r.With(s.requireCapability(capabilities.Audit)).Get("/audit-logs", s.handleListOrganizerAuditLogs)

			r.With(s.requireCapability(capabilities.CreateClub)).Post("/clubs", s.handleOnboardClub)
			r.With(s.requireCapability(capabilities.ClubMembers)).Get("/members", s.handleListClubMembers)
			r.With(s.requireCapability(capabilities.ClubMembers)).Post("/members", s.handleAddClubMember)
			r.With(s.requireCapability(capabilities.ClubMembers)).Patch("/members/{id}", s.handlePatchClubMember)
			r.With(s.requireCapability(capabilities.Applications)).Get("/applications", s.handleListApplications)
			r.With(s.requireCapability(capabilities.Applications)).Post("/applications/{id}/approve", s.handleApproveApplication)
			r.With(s.requireCapability(capabilities.Applications)).Post("/applications/{id}/reject", s.handleRejectApplication)

			r.With(s.requireCapability(capabilities.Wipe)).Delete("/members/{id}", s.handleDeleteClubMember)
			r.With(s.requireCapability(capabilities.Analytics)).Get("/analytics/summary", s.handleOrganizerAnalyticsSummary)
			r.With(s.requireCapability(capabilities.Wipe)).Post("/tournaments/{id}/reset/bracket", s.handleResetTournamentBracket)
			r.With(s.requireCapability(capabilities.Wipe)).Post("/tournaments/{id}/reset/matches", s.handleResetTournamentMatches)
			r.With(s.requireCapability(capabilities.Wipe)).Post("/tournaments/{id}/reset/play", s.handleResetTournamentPlay)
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
