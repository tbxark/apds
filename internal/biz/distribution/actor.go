package distribution

import "context"

// UploadActor identifies the administrator or the credential that owns an upload.
type UploadActor struct {
	Admin     bool
	TokenID   int64
	ProjectID int64
}

type uploadActorKey struct{}

func WithUploadActor(ctx context.Context, actor UploadActor) context.Context {
	return context.WithValue(ctx, uploadActorKey{}, actor)
}

func RequestUploadActor(ctx context.Context) UploadActor {
	actor, _ := ctx.Value(uploadActorKey{}).(UploadActor)
	return actor
}
