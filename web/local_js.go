//go:build js

package web

import "context"

// localContext: a handler that runs in the browser has no request.
func (d *decl) localContext(ctx context.Context, _ *appState) context.Context { return ctx }

// answering: a browser answers nobody.
func answering(context.Context) bool { return false }

func (d *decl) localLastingContext(ctx context.Context, _ *appState) (context.Context, func()) {
	return ctx, func() {}
}
