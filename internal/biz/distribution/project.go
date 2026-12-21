package distribution

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"
	"github.com/go-sphere/sphere/log"
	"github.com/tbxark/apds/internal/pkg/access"
	"github.com/tbxark/apds/internal/pkg/database/ent"
	"github.com/tbxark/apds/internal/pkg/database/ent/build"
	"github.com/tbxark/apds/internal/pkg/database/ent/project"
	"github.com/tbxark/apds/internal/pkg/database/ent/token"
	"github.com/tbxark/apds/internal/pkg/database/schema"
)

type CreateProjectInput struct {
	Name        string
	Description string
	Slug        string
	Platform    project.Platform
	BundleID    string
	Password    string
	MaxBuilds   int
}

type UpdateProjectInput struct {
	ID                 int64
	Name               string
	Description        string
	Slug               string
	MaxBuilds          int
	WebhookURL         string
	WebhookSecret      string
	ClearWebhookSecret bool
	// WebhookFormat is one of the WebhookFormat constants; empty keeps the
	// current format.
	WebhookFormat string
}

type ProjectSummary struct {
	BuildCount     int64
	TotalFileSize  int64
	TotalDownloads int64
	LatestBuild    *ent.Build
}

// newestReadyFirst orders ready builds by when they were published. IDs follow
// the order uploads were authorized, which differs when a slow upload finishes
// after a later one, so the ID only breaks ties within the same second.
var newestReadyFirst = []build.OrderOption{build.ByReadyAt(sql.OrderDesc()), build.ByID(sql.OrderDesc())}

func (u *Usecase) ProjectURL(slug string) string {
	return u.ProjectURLAt(u.conf.PublicBaseURL, slug)
}

// ProjectURLAt is ProjectURL on the given origin.
func (u *Usecase) ProjectURLAt(base, slug string) string {
	if slug == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/p/" + slug
}

func (u *Usecase) Project(ctx context.Context, id int64) (*ent.Project, error) {
	p, err := u.db.Project.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, ErrProjectNotFound
	}
	return p, err
}

func (u *Usecase) ProjectBySlug(ctx context.Context, slug string) (*ent.Project, error) {
	slug = strings.TrimSpace(strings.ToLower(slug))
	if slug == "" {
		return nil, ErrProjectNotFound
	}
	p, err := u.db.Project.Query().Where(project.SlugEQ(slug)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrProjectNotFound
	}
	return p, err
}

func (u *Usecase) CreateProject(ctx context.Context, in CreateProjectInput) (*ent.Project, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, ErrInvalidParameter
	}
	if in.MaxBuilds < 0 || in.MaxBuilds > 1000 {
		return nil, ErrInvalidParameter
	}
	hash, err := projectPassword(in.Password)
	if err != nil {
		return nil, err
	}
	exists, err := u.db.Project.Query().
		Where(project.PlatformEQ(in.Platform), project.BundleIDEQ(in.BundleID)).
		Exist(ctx)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrDuplicateProject
	}
	slug, err := u.allocateSlug(ctx, in.Slug, name, in.BundleID, string(in.Platform), 0)
	if err != nil {
		return nil, err
	}
	p, err := u.db.Project.Create().
		SetName(name).
		SetDescription(strings.TrimSpace(in.Description)).
		SetSlug(slug).
		SetPlatform(in.Platform).
		SetBundleID(in.BundleID).
		SetPasswordHash(hash).
		SetMaxBuilds(in.MaxBuilds).
		Save(ctx)
	if ent.IsValidationError(err) {
		return nil, ErrInvalidParameter
	}
	if ent.IsConstraintError(err) {
		// Re-check whether platform+bundle_id or slug collided.
		dupBundle, _ := u.db.Project.Query().Where(project.PlatformEQ(in.Platform), project.BundleIDEQ(in.BundleID)).Exist(ctx)
		if dupBundle {
			return nil, ErrDuplicateProject
		}
		return nil, ErrDuplicateSlug
	}
	return p, err
}

func (u *Usecase) UpdateProject(ctx context.Context, in UpdateProjectInput) (*ent.Project, error) {
	p, err := u.Project(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || in.MaxBuilds < 0 || in.MaxBuilds > 1000 {
		return nil, ErrInvalidParameter
	}
	webhookURL := strings.TrimSpace(in.WebhookURL)
	if err := validateWebhookTarget(webhookURL); err != nil {
		return nil, ErrInvalidParameter
	}
	if in.WebhookFormat != "" && !validWebhookFormat(in.WebhookFormat) {
		return nil, ErrInvalidParameter
	}
	slug, err := u.allocateSlug(ctx, in.Slug, name, p.BundleID, string(p.Platform), p.ID)
	if err != nil {
		return nil, err
	}
	update := u.db.Project.UpdateOneID(p.ID).
		SetName(name).
		SetDescription(strings.TrimSpace(in.Description)).
		SetSlug(slug).
		SetMaxBuilds(in.MaxBuilds).
		SetWebhookURL(webhookURL)
	if in.WebhookFormat != "" {
		update.SetWebhookFormat(project.WebhookFormat(in.WebhookFormat))
	}
	switch {
	case in.ClearWebhookSecret:
		update.SetWebhookSecret("")
	case in.WebhookSecret != "":
		update.SetWebhookSecret(in.WebhookSecret)
	}
	saved, err := update.Save(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrProjectNotFound
	}
	if ent.IsValidationError(err) {
		return nil, ErrInvalidParameter
	}
	if ent.IsConstraintError(err) {
		return nil, ErrDuplicateSlug
	}
	if err != nil {
		return nil, err
	}
	if saved.MaxBuilds > 0 {
		u.EnforceProjectRetention(ctx, saved.ID, saved.MaxBuilds)
	}
	return saved, nil
}

func (u *Usecase) ListProjects(ctx context.Context) ([]*ent.Project, error) {
	return u.db.Project.Query().Order(project.ByName(), project.ByID()).All(ctx)
}

func (u *Usecase) ProjectSummaries(ctx context.Context, projects []*ent.Project) (map[int64]ProjectSummary, error) {
	summaries := make(map[int64]ProjectSummary, len(projects))
	if len(projects) == 0 {
		return summaries, nil
	}
	ids := make([]int64, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	var totals []struct {
		ProjectID int64 `json:"project_id"`
		Count     int64 `json:"n"`
		Size      int64 `json:"size"`
		Downloads int64 `json:"downloads"`
	}
	if err := u.db.Build.Query().
		Where(build.ProjectIDIn(ids...), build.StatusEQ(build.StatusReady)).
		GroupBy(build.FieldProjectID).
		Aggregate(
			ent.As(ent.Count(), "n"),
			ent.As(ent.Sum(build.FieldFileSize), "size"),
			ent.As(ent.Sum(build.FieldDownloadCount), "downloads"),
		).Scan(ctx, &totals); err != nil {
		return nil, err
	}
	for _, t := range totals {
		summaries[t.ProjectID] = ProjectSummary{BuildCount: t.Count, TotalFileSize: t.Size, TotalDownloads: t.Downloads}
	}
	for _, p := range projects {
		if p.RetiredDownloads == 0 {
			continue
		}
		s := summaries[p.ID]
		s.TotalDownloads += p.RetiredDownloads
		summaries[p.ID] = s
	}
	for _, t := range totals {
		row, err := u.db.Build.Query().
			Where(build.ProjectIDEQ(t.ProjectID), build.StatusEQ(build.StatusReady)).
			Order(newestReadyFirst...).
			First(ctx)
		if err != nil {
			return nil, err
		}
		s := summaries[t.ProjectID]
		s.LatestBuild = row
		summaries[t.ProjectID] = s
	}
	return summaries, nil
}

func (u *Usecase) UpdateProjectAccess(ctx context.Context, id int64, password string) (*ent.Project, error) {
	hash, err := projectPassword(password)
	if err != nil {
		return nil, err
	}
	p, err := u.db.Project.UpdateOneID(id).SetPasswordHash(hash).AddAccessVersion(1).Save(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrProjectNotFound
	}
	return p, err
}

func (u *Usecase) DeleteProject(ctx context.Context, id int64, force bool) (err error) {
	if _, err := u.Project(ctx, id); err != nil {
		return err
	}
	if !force {
		published, err := u.db.Build.Query().Where(build.ProjectIDEQ(id), build.StatusEQ(build.StatusReady)).Exist(ctx)
		if err != nil {
			return err
		}
		if published {
			return ErrProjectHasBuilds
		}
	}
	// Stop upload tokens first, so no new pending build appears while the
	// project's builds are being removed. Uploads check their token on every PUT.
	// If the delete then fails, the project stays, and so do its tokens.
	active, err := u.db.Token.Query().Where(token.ProjectIDEQ(id), token.RevokedAtEQ(0)).IDs(ctx)
	if err != nil {
		return err
	}
	if len(active) > 0 {
		if _, err := u.db.Token.Update().Where(token.IDIn(active...)).SetRevokedAt(time.Now().Unix()).Save(ctx); err != nil {
			return err
		}
		defer func() {
			if err == nil {
				return
			}
			restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if _, restoreErr := u.db.Token.Update().Where(token.IDIn(active...)).SetRevokedAt(0).Save(restore); restoreErr != nil {
				log.Error("restoring upload tokens after a failed project delete", log.Int64("project_id", id), log.Err(restoreErr))
			}
		}()
	}
	// A project without a published build is deleted along with its pending
	// uploads; a forced delete takes every build.
	doomed := build.ProjectIDEQ(id)
	if !force {
		doomed = build.And(doomed, build.StatusEQ(build.StatusPending))
	}
	builds, err := u.db.Build.Query().Where(doomed).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range builds {
		if err := u.Delete(ctx, row.UploadID); err != nil && !errors.Is(err, ErrBuildNotFound) {
			return err
		}
	}
	tx, err := u.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	hasBuilds, err := tx.Build.Query().Where(build.ProjectIDEQ(id)).Exist(ctx)
	if err != nil {
		return err
	}
	if hasBuilds {
		return ErrProjectHasBuilds
	}
	if _, err := tx.Token.Delete().Where(token.ProjectIDEQ(id)).Exec(ctx); err != nil {
		return err
	}
	if err := tx.Project.DeleteOneID(id).Exec(ctx); err != nil {
		if ent.IsNotFound(err) {
			return ErrProjectNotFound
		}
		return err
	}
	return tx.Commit()
}

func (u *Usecase) ListProjectBuilds(ctx context.Context, id, page int64, size int, search, status string) ([]*ent.Build, int64, int64, error) {
	if _, err := u.Project(ctx, id); err != nil {
		return nil, 0, 0, err
	}
	query := u.db.Build.Query().Where(build.ProjectIDEQ(id))
	switch status {
	case "ready":
		query = query.Where(build.StatusEQ(build.StatusReady))
	case "pending":
		query = query.Where(build.StatusEQ(build.StatusPending))
	}
	if q := strings.TrimSpace(search); q != "" {
		query = query.Where(build.Or(
			build.AppTitleContainsFold(q),
			build.BundleVersionContainsFold(q),
			build.BuildNumberContainsFold(q),
			build.ReleaseNotesContainsFold(q),
			build.UploadIDContainsFold(q),
		))
	}
	count, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, 0, err
	}
	pages := int64((count + size - 1) / size)
	if page >= pages {
		return nil, pages, int64(count), nil
	}
	rows, err := query.Order(build.ByID(sql.OrderDesc())).Offset(int(page) * size).Limit(size).All(ctx)
	return rows, pages, int64(count), err
}

func (u *Usecase) ListRecentReadyBuildsByProject(ctx context.Context, projectID int64, limit int) ([]*ent.Build, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := u.db.Build.Query().
		Where(build.ProjectIDEQ(projectID), build.StatusEQ(build.StatusReady)).
		Order(newestReadyFirst...).
		Limit(limit * 2).
		All(ctx)
	if err != nil {
		return nil, err
	}
	available := make([]*ent.Build, 0, min(len(rows), limit))
	for _, row := range rows {
		exists, err := u.store.IsFileExists(ctx, row.StorageKey)
		if err != nil {
			return nil, err
		}
		if exists {
			available = append(available, row)
			if len(available) >= limit {
				break
			}
		}
	}
	return available, nil
}

// EnforceProjectRetention deletes the oldest ready builds exceeding maxBuilds.
func (u *Usecase) EnforceProjectRetention(ctx context.Context, projectID int64, maxBuilds int) {
	if maxBuilds <= 0 {
		return
	}
	if _, err := u.deleteOlderReadyBuilds(ctx, projectID, maxBuilds); err != nil {
		log.Warn("retention cleanup failed", log.Int64("project_id", projectID), log.Err(err))
	}
}

// CleanupBuilds deletes every ready build of the project except the newest keepLatest
// ones and reports how many were removed. Pending uploads are left to the sweeper.
func (u *Usecase) CleanupBuilds(ctx context.Context, projectID int64, keepLatest int) (int64, error) {
	if keepLatest < 1 || keepLatest > 1000 {
		return 0, ErrInvalidParameter
	}
	if _, err := u.Project(ctx, projectID); err != nil {
		return 0, err
	}
	return u.deleteOlderReadyBuilds(ctx, projectID, keepLatest)
}

// deleteOlderReadyBuilds keeps going after a failed delete and returns the joined errors.
func (u *Usecase) deleteOlderReadyBuilds(ctx context.Context, projectID int64, keep int) (int64, error) {
	excess, err := u.db.Build.Query().
		Where(build.ProjectIDEQ(projectID), build.StatusEQ(build.StatusReady)).
		Order(newestReadyFirst...).
		Offset(keep).
		All(ctx)
	if err != nil {
		return 0, err
	}
	var (
		removed int64
		errs    []error
	)
	for _, row := range excess {
		err := u.Delete(ctx, row.UploadID)
		switch {
		case err == nil:
			removed++
		case errors.Is(err, ErrBuildNotFound):
		default:
			errs = append(errs, fmt.Errorf("%s: %w", row.UploadID, err))
		}
	}
	return removed, errors.Join(errs...)
}

func (u *Usecase) allocateSlug(ctx context.Context, requested, name, bundleID, platform string, excludeID int64) (string, error) {
	req := strings.TrimSpace(strings.ToLower(requested))
	if req != "" {
		if !schema.ValidSlug(req) {
			return "", ErrInvalidParameter
		}
		q := u.db.Project.Query().Where(project.SlugEQ(req))
		if excludeID != 0 {
			q = q.Where(project.IDNEQ(excludeID))
		}
		taken, err := q.Exist(ctx)
		if err != nil {
			return "", err
		}
		if taken {
			return "", ErrDuplicateSlug
		}
		return req, nil
	}

	base := slugify(name, bundleID, platform)
	candidates := []string{base, trimSlug(base+"-"+platform, 64)}
	for i := 2; i <= 20; i++ {
		candidates = append(candidates, trimSlug(base+"-"+strconv.Itoa(i), 64))
	}
	for _, candidate := range candidates {
		q := u.db.Project.Query().Where(project.SlugEQ(candidate))
		if excludeID != 0 {
			q = q.Where(project.IDNEQ(excludeID))
		}
		taken, err := q.Exist(ctx)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	var suffix [3]byte
	_, _ = rand.Read(suffix[:])
	return trimSlug(base+"-"+hex.EncodeToString(suffix[:]), 64), nil
}

func slugify(name, bundleID, platform string) string {
	s := cleanSlugPart(name)
	if s == "" {
		parts := strings.Split(bundleID, ".")
		s = cleanSlugPart(parts[len(parts)-1])
	}
	if s == "" {
		s = cleanSlugPart(bundleID)
	}
	if s == "" {
		s = "app"
	}
	return trimSlug(s+"-"+platform, 64)
}

func cleanSlugPart(input string) string {
	var b strings.Builder
	prevDash := true
	for _, r := range strings.ToLower(input) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case !prevDash && (r == '-' || r == '_' || r == '.' || unicode.IsSpace(r)):
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func trimSlug(s string, maxLen int) string {
	s = strings.Trim(s, "-")
	if len(s) > maxLen {
		s = strings.Trim(s[:maxLen], "-")
	}
	if s == "" {
		return "app"
	}
	return s
}

func validateWebhookTarget(raw string) error {
	if raw == "" {
		return nil
	}
	if utf8.RuneCountInString(raw) > 1024 {
		return ErrInvalidParameter
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return ErrInvalidParameter
	}
	return nil
}

func projectPassword(password string) (string, error) {
	if password == "" {
		return "", nil
	}
	if !access.ValidPassword(password) {
		return "", ErrInvalidParameter
	}
	return access.HashPassword(password)
}
