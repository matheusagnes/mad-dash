package commands

import (
	"context"

	"go.laravel.com/console"

	"app/posting"
)

// PublishPosts sends out the posts whose time has come, asks the networks about the ones that nobody
// knows of, and keeps the accounts alive.
type PublishPosts struct{}

func (*PublishPosts) Name() string        { return "mad-dash:publish-posts" }
func (*PublishPosts) Description() string { return "Publish the confirmed posts whose time has come" }

func (*PublishPosts) Run(ctx context.Context, _ *console.Console) error { return posting.Tick(ctx) }

type PrunePosts struct{}

func (*PrunePosts) Name() string { return "mad-dash:prune-post-files" }
func (*PrunePosts) Description() string {
	return "Delete the pictures and videos that no post has for a long time"
}

func (*PrunePosts) Run(ctx context.Context, _ *console.Console) error { return posting.Prune(ctx) }
