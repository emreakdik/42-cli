package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/tui"
)

func newChatCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "chat",
		Short: i18n.T("cmd.chat.short"),
		Long:  i18n.T("cmd.chat.long"),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !isInteractiveTTY() {
				return &UserError{
					Message: i18n.T("root.err.tty_required"),
					Hint:    i18n.T("root.err.tty_hint"),
				}
			}
			return runInteractiveDashboard(cmd, opts, true)
		},
	}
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
