package alerts

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// sayGoodbye sends the last message of a channel to where it sent until now. The
// channel may be gone or changed, and is told nothing of how that went.
func (w *Channels) sayGoodbye(ctx context.Context, g *storage.Goodbye) error {
	repo := w.db.Alerts()
	ok, last, err := repo.ClaimGoodbye(ctx, g, w.now())
	if err != nil || !ok {
		return err
	}
	ch := &storage.AlertChannel{ID: "goodbye", Name: g.Name, Kind: g.Kind, Target: g.Target, Language: g.Language, TimeZone: g.TimeZone}
	if mails := w.mails(ch); mails != nil {
		err := repo.ReserveAccountMails(ctx, "goodbye:"+g.Channel, *mails, w.now())
		if limit, ok := errors.AsType[*storage.MailLimitError](err); ok && !last {
			return repo.PostponeGoodbye(ctx, g, limit.Until)
		}
		if err != nil {
			return err
		}
	}
	events, err := g.Told()
	if err != nil {
		return errors.Join(err, repo.EndGoodbye(ctx, g))
	}
	settings, err := g.Settings()
	err = w.postTo(ctx, ch, settings, err, message{delivery: g.Events[0].ID, events: events})
	if ctx.Err() != nil {
		return nil // the server stops: the next leader tries again
	}
	failed, ok := errors.AsType[*notify.SendError](err)
	if ok && failed.Retry && !last {
		if failed.Wait > 0 {
			return errors.Join(err, repo.PostponeGoodbye(ctx, g, w.now().Add(failed.Wait)))
		}
		return err
	}
	return errors.Join(err, repo.EndGoodbye(ctx, g))
}
