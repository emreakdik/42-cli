package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/tui"
)

func newChatCmd(opts *rootOptions) *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "chat [login]",
		Short: i18n.T("cmd.chat.short"),
		Long:  i18n.T("cmd.chat.long"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isInteractiveTTY() {
				return &UserError{
					Message: i18n.T("root.err.tty_required"),
					Hint:    i18n.T("root.err.tty_hint"),
				}
			}
			start := tui.ChatStart{Project: project}
			if len(args) > 0 && project != "" {
				return &UserError{Message: i18n.T("chat.err.login_or_project")}
			}
			if len(args) > 0 {
				start.Login = strings.TrimPrefix(args[0], "@")
			}
			if ok, err := ensureLoggedIn(cmd); !ok {
				return err
			}
			return runChat(cmd.Context(), opts, start)
		},
	}
	cmd.Flags().StringVarP(&project, "project", "p", "", i18n.T("chat.flag.project"))
	return cmd
}

func runChat(ctx context.Context, opts *rootOptions, start tui.ChatStart) error {
	_, provider, err := buildAPIClientWithTokens(opts)
	if err != nil {
		return err
	}
	defer pauseGlobalSpinner()()
	return tui.RunChat(ctx, newChatService(provider), start)
}

// chatService adapts chat.Client and the saved opt-in flag to tui.ChatService.
type chatService struct {
	provider *storedTokenProvider
	client   *chat.Client
}

func newChatService(provider *storedTokenProvider) *chatService {
	return &chatService{
		provider: provider,
		client:   chat.NewClient(provider.cfg.EffectiveBrokerURL(), provider),
	}
}

func (s *chatService) Joined() bool { return s.provider.cfg.ChatJoined }

func (s *chatService) SetJoined(joined bool) error {
	cfg, err := s.provider.store.LoadConfig()
	if err != nil {
		return fmt.Errorf("load chat setting: %w", err)
	}
	cfg.ChatJoined = joined
	if err := s.provider.store.SaveConfig(cfg); err != nil {
		return fmt.Errorf("save chat setting: %w", err)
	}
	s.provider.cfg.ChatJoined = joined
	return nil
}

func (s *chatService) Connect(ctx context.Context) (tui.ChatSession, error) {
	// Tokens from the user's own 42 app never leave for the broker; it would refuse them anyway.
	if !s.provider.cfg.IsBrokerMode() {
		return nil, chat.ErrOneClickRequired
	}
	session, err := s.client.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return session, nil
}
