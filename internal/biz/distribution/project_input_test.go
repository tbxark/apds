package distribution

import (
	"errors"
	"strings"
	"testing"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

func TestProjectTextIsChecked(t *testing.T) {
	s := newAuditSite(t)
	valid := CreateProjectInput{
		Name:        "Demo",
		Description: "first line\nsecond line\twith a tab",
		Platform:    databasev1.Platform_PLATFORM_IOS,
		BundleID:    "com.example.demo",
	}
	p, err := s.uc.CreateProject(s.ctx, valid)
	if err != nil {
		t.Fatal(err)
	}
	if p.Description != valid.Description || p.WebhookFormat != databasev1.WebhookFormat_WEBHOOK_FORMAT_JSON {
		t.Fatalf("created project = %v", p)
	}

	for name, change := range map[string]func(*UpdateProjectInput){
		"control character in the name":           func(in *UpdateProjectInput) { in.Name = "De\x00mo" },
		"line break in the name":                  func(in *UpdateProjectInput) { in.Name = "De\nmo" },
		"long name":                               func(in *UpdateProjectInput) { in.Name = strings.Repeat("名", 101) },
		"control character in the description":    func(in *UpdateProjectInput) { in.Description = "a\x07b" },
		"long description":                        func(in *UpdateProjectInput) { in.Description = strings.Repeat("a", 501) },
		"control character in the webhook secret": func(in *UpdateProjectInput) { in.WebhookSecret = "a\nb" },
		"long webhook secret":                     func(in *UpdateProjectInput) { in.WebhookSecret = strings.Repeat("a", 257) },
		"unknown webhook format":                  func(in *UpdateProjectInput) { in.WebhookFormat = "teams" },
	} {
		t.Run(name, func(t *testing.T) {
			in := UpdateProjectInput{ID: p.Id, Name: p.Name, Description: p.Description, Slug: p.Slug}
			change(&in)
			if _, err := s.uc.UpdateProject(s.ctx, in); !errors.Is(err, ErrInvalidParameter) {
				t.Errorf("UpdateProject = %v, want ErrInvalidParameter", err)
			}
			create := valid
			create.BundleID = "com.example.other"
			create.Name, create.Description = in.Name, in.Description
			if create.Name == valid.Name && create.Description == valid.Description {
				return
			}
			if _, err := s.uc.CreateProject(s.ctx, create); !errors.Is(err, ErrInvalidParameter) {
				t.Errorf("CreateProject = %v, want ErrInvalidParameter", err)
			}
		})
	}

	if saved, err := s.uc.UpdateProject(s.ctx, UpdateProjectInput{ID: p.Id, Name: strings.Repeat("名", 100), Slug: p.Slug, WebhookFormat: "slack"}); err != nil ||
		saved.WebhookFormat != databasev1.WebhookFormat_WEBHOOK_FORMAT_SLACK {
		t.Fatalf("UpdateProject = %v, %v", saved, err)
	}
	// An empty format keeps the current one.
	if saved, err := s.uc.UpdateProject(s.ctx, UpdateProjectInput{ID: p.Id, Name: "Demo", Slug: p.Slug}); err != nil ||
		saved.WebhookFormat != databasev1.WebhookFormat_WEBHOOK_FORMAT_SLACK {
		t.Fatalf("UpdateProject without a format = %v, %v", saved, err)
	}
}
