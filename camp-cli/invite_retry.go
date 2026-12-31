package campcli

import (
	"errors"

	"github.com/denisqq/agent-camp/installer/connection"
)

// Keep recovery advice at the explicit CLI entry points. The wizard has
// its own flow. Installation failures happen after the claim is complete.
func inviteRetryError(err error, setup bool) error {
	var reason string
	switch {
	case errors.Is(err, connection.ErrInvitationDenied):
		reason = connection.ErrInvitationDenied.Error() + ". An earlier attempt may already have registered a device." +
			" If a retry is denied again, stop and ask the owner to check registration before issuing another invitation."
	case errors.Is(err, connection.ErrPendingInvitation):
		reason = "A different invitation conflicts with the saved attempt."
	case errors.Is(err, connection.ErrPendingInvitationName):
		reason = "The saved attempt uses a different agent name."
	case errors.Is(err, connection.ErrPendingName):
		return errors.New("The saved attempt uses a different agent name. Retry with the original agent name.")
	default:
		return err
	}
	msg := reason + "\nTo resume, repeat the original command with the same server, profile, clients and agent name." +
		" Omit --invite-stdin and do not supply a new code. Do not repeat --reset-pending when resuming." +
		" Resuming a replacement can switch this profile to the new agent. Restart the bridge after switching." +
		"\nOnly to abandon the saved attempt, check with the owner first, then use camp connect with --reset-pending and a valid invitation." +
		" Resetting does not revoke an active agent. If you selected no clients, use camp connect generic."
	if setup {
		msg += " Pass clients as positional arguments. Use --agent-name for the agent name you supplied with setup --name."
	}
	return errors.New(msg)
}
