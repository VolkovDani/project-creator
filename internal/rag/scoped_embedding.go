package rag

import (
	"context"
	"errors"
)

// ScopedEmbeddingProfile returns the active adapter only after checking project access.
func (s *Service) ScopedEmbeddingProfile(ctx context.Context, workspace, project string) (string, error) {
	if err := s.authorize(ctx, workspace, project); err != nil {
		return "", err
	}
	profile := s.profile()
	if profile == "" {
		return "", ErrNotConfigured
	}
	if active, configured, err := s.activeProfile(ctx, workspace); err != nil {
		return "", err
	} else if configured && active != profile {
		return "", ErrInactiveProfile
	}
	return profile, nil
}

// EmbedProject uses the existing background admission gate for scoped inputs
// loaded by a project feature. The caller owns source selection and persistence.
func (s *Service) EmbedProject(ctx context.Context, workspace, project, profile string, texts []string) ([][]float32, error) {
	if err := validateEmbeddingInput(texts); err != nil {
		return nil, err
	}
	var vectors [][]float32
	err := s.withInference(ctx, false, func() error {
		current, err := s.ScopedEmbeddingProfile(ctx, workspace, project)
		if err != nil {
			return err
		}
		if current != profile {
			return ErrInactiveProfile
		}
		vectors, err = s.embedder.Embed(ctx, texts)
		if err != nil {
			return err
		}
		if len(vectors) != len(texts) {
			return errors.New("embedding result count mismatch")
		}
		for _, vector := range vectors {
			if err := validateEmbeddingVector(vector); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return vectors, nil
}
