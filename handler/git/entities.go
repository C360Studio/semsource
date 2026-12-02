package git

import (
	"fmt"
	"strings"
	"time"

	"github.com/c360studio/semengine/message"
	semvocab "github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// BuildCommitEntity constructs a RawEntity for a git commit.
// Instance is the full object name: a prefix is not unique within a repository.
// Exported for white-box testing.
func BuildCommitEntity(fullSHA, authorFull, subject, system string) handler.RawEntity {
	return handler.RawEntity{
		SourceType: handler.SourceTypeGit,
		Domain:     handler.DomainGit,
		System:     system,
		EntityType: "commit",
		Instance:   fullSHA,
		Properties: map[string]any{
			"sha":       fullSHA,
			"short_sha": shortSHA(fullSHA),
			"author":    authorFull,
			"subject":   subject,
		},
	}
}

// BuildAuthorEntity constructs a RawEntity for a git commit author.
// Instance is the reversibly encoded email, so two emails never share it.
// Exported for white-box testing.
func BuildAuthorEntity(name, email, system string) handler.RawEntity {
	return handler.RawEntity{
		SourceType: handler.SourceTypeGit,
		Domain:     handler.DomainGit,
		System:     system,
		EntityType: "author",
		Instance:   entityid.EncodeInstance(email),
		Properties: map[string]any{
			"name":  name,
			"email": email,
		},
	}
}

// BuildBranchEntity constructs a RawEntity for a git branch.
// Instance is the reversibly encoded branch name.
// Exported for white-box testing.
func BuildBranchEntity(branchName, headSHA, system string) handler.RawEntity {
	sha := shortSHA(headSHA)

	return handler.RawEntity{
		SourceType: handler.SourceTypeGit,
		Domain:     handler.DomainGit,
		System:     system,
		EntityType: "branch",
		Instance:   entityid.EncodeInstance(branchName),
		Properties: map[string]any{
			"name":     branchName,
			"head_sha": sha,
		},
	}
}

// --------------------------------------------------------------------------
// Typed entity structs — bypass the normalizer, build triples directly.
// These follow the same pattern as source/ast.CodeEntity.
// --------------------------------------------------------------------------

// CommitEntity is a fully-typed git commit entity that produces triples
// using canonical vocabulary predicates.
type CommitEntity struct {
	ID        string
	SHA       string
	ShortSHA  string
	Author    string
	Subject   string
	System    string
	Org       string
	Platform  string
	IndexedAt time.Time

	// Relationship data used to build relationship triples. AuthorID is the
	// author entity's ID, empty when that entity was refused.
	TouchedFiles []string
	AuthorID     string
	// TouchesOmitted, when set, is why TouchedFiles is empty: the object of
	// the single commit-touches-omitted triple.
	TouchesOmitted string
}

// newCommitEntity constructs a CommitEntity and builds its deterministic ID
// from the full object name. When that ID exceeds the entity-ID byte limit,
// Build shortens the instance to a digest, and two commits could then share
// one entity; it returns entityid.ErrInstanceTooLong instead.
func newCommitEntity(authority entityid.Authority, fullSHA, authorFull, subject, system string, indexedAt time.Time) (*CommitEntity, error) {
	id := authority.Build(system, "git", "commit", fullSHA)
	if id[strings.LastIndexByte(id, '.')+1:] != fullSHA {
		return nil, fmt.Errorf("git commit %s: %w", fullSHA, entityid.ErrInstanceTooLong)
	}
	return &CommitEntity{
		ID:        id,
		SHA:       fullSHA,
		ShortSHA:  shortSHA(fullSHA),
		Author:    authorFull,
		Subject:   subject,
		System:    system,
		Org:       authority.Org,
		Platform:  authority.Platform,
		IndexedAt: indexedAt,
	}, nil
}

// Triples converts the CommitEntity to a slice of message.Triple for graph storage.
func (e *CommitEntity) Triples() []message.Triple {
	now := e.IndexedAt
	triples := []message.Triple{
		// Title makes the commit NAME_INDEX-visible (search-ranking-and-reach D4).
		{Subject: e.ID, Predicate: source.DcTitle, Object: e.Subject, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitCommitSHA, Object: e.SHA, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitCommitShortSHA, Object: e.ShortSHA, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitCommitAuthor, Object: e.Author, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitCommitSubject, Object: e.Subject, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
	}
	// File-touch relationship triples.
	for _, f := range e.TouchedFiles {
		triples = append(triples, message.Triple{
			Subject:    e.ID,
			Predicate:  source.GitCommitTouches,
			Object:     f,
			Source:     entityid.PlatformSemsource,
			Timestamp:  now,
			Confidence: 1.0,
		})
	}
	if e.TouchesOmitted != "" {
		triples = append(triples, message.Triple{
			Subject:    e.ID,
			Predicate:  source.GitCommitTouchesOmitted,
			Object:     e.TouchesOmitted,
			Source:     entityid.PlatformSemsource,
			Timestamp:  now,
			Confidence: 1.0,
		})
	}
	// Authored-by relationship triple: Object is the author entity ID.
	if e.AuthorID != "" {
		triples = append(triples, message.Triple{
			Subject:    e.ID,
			Predicate:  source.GitCommitAuthoredBy,
			Object:     e.AuthorID,
			Datatype:   message.EntityReferenceDatatype,
			Source:     entityid.PlatformSemsource,
			Timestamp:  now,
			Confidence: 1.0,
		})
	}
	return triples
}

// EntityState converts the CommitEntity to a handler.EntityState for graph publication.
func (e *CommitEntity) EntityState() *handler.EntityState {
	return &handler.EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: semvocab.IndexingProfileContent,
	}
}

// AuthorEntity is a fully-typed git author entity.
type AuthorEntity struct {
	ID        string
	Name      string
	Email     string
	System    string
	Org       string
	IndexedAt time.Time
}

// newAuthorEntity constructs an AuthorEntity whose ID encodes the email. It
// returns entityid.ErrInstanceTooLong when that ID cannot fit.
func newAuthorEntity(authority entityid.Authority, name, email, system string, indexedAt time.Time) (*AuthorEntity, error) {
	id, err := authority.BuildEncoded(system, "git", "author", email)
	if err != nil {
		return nil, fmt.Errorf("git author: %w", err)
	}
	return &AuthorEntity{
		ID:        id,
		Name:      name,
		Email:     email,
		System:    system,
		Org:       authority.Org,
		IndexedAt: indexedAt,
	}, nil
}

// Triples converts the AuthorEntity to a slice of message.Triple for graph storage.
func (e *AuthorEntity) Triples() []message.Triple {
	now := e.IndexedAt
	return []message.Triple{
		{Subject: e.ID, Predicate: source.DcTitle, Object: e.Name, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitAuthorName, Object: e.Name, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitAuthorEmail, Object: e.Email, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
	}
}

// EntityState converts the AuthorEntity to a handler.EntityState for graph publication.
func (e *AuthorEntity) EntityState() *handler.EntityState {
	return &handler.EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: semvocab.IndexingProfileControl,
	}
}

// BranchEntity is a fully-typed git branch entity.
type BranchEntity struct {
	ID         string
	BranchName string
	HeadSHA    string
	System     string
	Org        string
	IndexedAt  time.Time
}

// newBranchEntity constructs a BranchEntity whose ID encodes the branch name.
// It returns entityid.ErrInstanceTooLong when that ID cannot fit.
func newBranchEntity(authority entityid.Authority, branchName, headSHA, system string, indexedAt time.Time) (*BranchEntity, error) {
	id, err := authority.BuildEncoded(system, "git", "branch", branchName)
	if err != nil {
		return nil, fmt.Errorf("git branch: %w", err)
	}
	return &BranchEntity{
		ID:         id,
		BranchName: branchName,
		HeadSHA:    shortSHA(headSHA),
		System:     system,
		Org:        authority.Org,
		IndexedAt:  indexedAt,
	}, nil
}

// Triples converts the BranchEntity to a slice of message.Triple for graph storage.
func (e *BranchEntity) Triples() []message.Triple {
	now := e.IndexedAt
	return []message.Triple{
		{Subject: e.ID, Predicate: source.DcTitle, Object: e.BranchName, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitBranchName, Object: e.BranchName, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.GitBranchHeadSHA, Object: e.HeadSHA, Source: entityid.PlatformSemsource, Timestamp: now, Confidence: 1.0},
	}
}

// EntityState converts the BranchEntity to a handler.EntityState for graph publication.
func (e *BranchEntity) EntityState() *handler.EntityState {
	return &handler.EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: semvocab.IndexingProfileControl,
	}
}
