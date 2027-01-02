package konnect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/auth"
	"github.com/kong/kongctl/internal/konnect/httpclient"
)

var (
	openLoginBrowser      = openBrowser
	newIdentityHTTPClient = func() *http.Client { return httpclient.NewHTTPClient(15 * time.Second) }
)

func openBrowser(address string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", address)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		command = exec.Command("xdg-open", address)
	}
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}

func connectedAppsInstructions(address string, styled bool) string {
	if styled {
		styles := loginUI()
		return fmt.Sprintf("%s\n\n%s\n  %s\n\n%s", styles.heading.Render("Kong Konnect browser login"),
			styles.label.Render("Open this URL in your browser:"), styles.value.Render(address),
			styles.muted.Render("Waiting for authorization..."))
	}
	return fmt.Sprintf(
		"Kong Konnect browser login\n\nOpen this URL in your browser:\n  %s\n\nWaiting for authorization...",
		address,
	)
}

func connectedAppsAnimationStatus(styled bool) string {
	status := "Waiting for authorization in your browser..."
	if styled {
		return loginUI().muted.Render(status)
	}
	return status
}

func (c *loginKonnectCmd) runConnectedApps(
	helper cmd.Helper,
	cfg config.Hook,
	streams *iostreams.IOStreams,
	styled bool,
) error {
	base, err := common.ResolveIdentityBaseURL(c.Command, cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(helper.GetContext(), os.Interrupt)
	defer stop()
	flow, err := auth.BeginConnectedApps(
		ctx,
		cfg,
		newIdentityHTTPClient(),
		base,
		cfg.GetString(common.ClientNameConfigPath),
	)
	if err != nil {
		return err
	}
	defer flow.Close()
	instructions := connectedAppsInstructions(flow.URL, styled)
	// Print before the best-effort browser launch, including in animated mode.
	if !shouldAnimateLoginBanner(streams, c.noAnimate, c.noImage) {
		if err := displayLoginBanner(streams, c.noImage); err != nil {
			return err
		}
	}
	fmt.Fprintln(streams.Out, instructions)
	_ = openLoginBrowser(flow.URL)
	var token *auth.AccessToken
	if shouldAnimateLoginBanner(streams, c.noAnimate, c.noImage) {
		token, err = runAnimatedLoginInstructions(
			ctx,
			streams,
			connectedAppsAnimationStatus(styled),
			0,
			time.Now().Add(auth.ConnectedAppsTimeout),
			flow.Wait,
		)
	} else {
		token, err = flow.Wait(ctx)
	}
	if errors.Is(err, context.Canceled) {
		c.SilenceUsage = true
		c.SilenceErrors = true
	}
	if err != nil {
		return err
	}
	if err := auth.SaveAccessToken(cfg, token); err != nil {
		return err
	}
	displayLoginSuccess(streams.Out, styled)
	grantedScope := strings.Fields(token.Token.Scope)
	if len(grantedScope) > 0 && !slices.Contains(grantedScope, "konnect:write") {
		fmt.Fprintln(streams.Out, "Notice: the granted scope does not include konnect:write.")
	}
	return nil
}
