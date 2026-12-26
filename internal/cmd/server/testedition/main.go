// Command testedition is the smallest edition (server.Edition) that uses every
// point there is. It is for TestEdition only and in no release: a change that
// breaks a point has to show in this repository.
package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/checks"
	servercmd "github.com/WangYihang/Platypus/internal/cmd/server"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/server"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	"github.com/WangYihang/Platypus/internal/utils/config"
	"github.com/WangYihang/Platypus/pkg/version"
)

//go:embed migrations/*.sql
var migrations embed.FS

type options struct {
	Note      string `name:"sample-note" env:"PLATYPUS_SAMPLE_NOTE" default:"none" placeholder:"TEXT" help:"What the notes say."`
	Token     string `name:"sample-token" env:"PLATYPUS_SAMPLE_TOKEN" secret:"true" placeholder:"TOKEN" help:"A secret."`
	TokenFile string `name:"sample-token-file" env:"PLATYPUS_SAMPLE_TOKEN_FILE" placeholder:"PATH" help:"Read --sample-token from this file."`

	Sample struct {
		Say struct {
			Text string `arg:"" help:"What to say."`
		} `cmd:"" help:"Say it."`
	} `cmd:"" help:"Commands of the sample edition."`
}

func (o *options) Resolve() error {
	if o.TokenFile == "" {
		return nil
	}
	text, err := os.ReadFile(o.TokenFile)
	o.Token = string(text)
	return err
}

func (o *options) Check() error {
	if o.Note == "" {
		return errors.New("--sample-note is empty")
	}
	return nil
}

func main() {
	version.Edition = "sample.1"
	o := &options{}
	os.Exit(servercmd.MainOf(server.Edition{
		Schema: &storage.EditionSchema{
			Name: "sample", Files: migrations,
			KeepActivity: `EXISTS (SELECT 1 FROM sample_notes n WHERE n.activity_id = activities.id)`,
		},
		Options: o,
		Command: func(_ *config.Options, command string) int {
			fmt.Println(command, o.Sample.Say.Text, o.Note)
			return 3
		},
		Start: o.start,
		SignIn: signin.Hooks{
			Access: func(ctx context.Context, db *storage.DB, userID string) error {
				var out int
				err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sample_out WHERE user_id = ?`, userID).Scan(&out)
				if err == nil && out > 0 {
					return &signin.Refused{Msg: "this user is out"}
				}
				return err
			},
			FactorDone: func(context.Context, *storage.DB, string) (bool, error) { return false, nil },
			Confirm: func(_ context.Context, _ *storage.DB, _, _, proof string) error {
				if proof != "sample" {
					return &signin.Refused{Msg: "not the proof"}
				}
				return nil
			},
			UserChange: func(ctx context.Context, w *storage.WriteReader, userID string, _ user.Role) error {
				var keep int
				err := w.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE id = ? AND username = 'keep'`, userID).Scan(&keep)
				if err == nil && keep > 0 {
					return &signin.Refused{Msg: "this user stays"}
				}
				return err
			},
		},
		Restored: func(ctx context.Context, db *storage.DB) error {
			_, err := db.ExecContext(ctx, `UPDATE sample_state SET restored = restored + 1`)
			return err
		},
	}))
}

type (
	noted struct {
		Notes    int    `json:"notes"`
		Leaders  int    `json:"leaders"`
		Restored int    `json:"restored"`
		By       string `json:"by"`
	}
	body struct {
		Note string `json:"note"`
	}
)

func (o *options) start(h server.Host) error {
	if o.Note == "refuse" {
		return errors.New("the sample edition refuses to start")
	}
	notes := prometheus.NewCounter(prometheus.CounterOpts{Name: "platypus_sample_notes_total", Help: "Notes taken."})
	h.Metrics(notes)
	h.Leader("sample", func(ctx context.Context) {
		if _, err := h.DB.ExecContext(ctx, `UPDATE sample_state SET leaders = leaders + 1`); err != nil {
			log.Error("sample: %v", err)
		}
		<-ctx.Done()
	})

	note := operations.Define(h.Operations, operations.Spec{
		Name: "sample_note", Action: authz.AdminSettings, Reach: operations.ReachNoHosts, SideEffect: operations.Destructive,
		Audit: &operations.AuditSpec{Category: storage.CategoryServer, Action: "sample.note"},
	}, func(ctx context.Context, _ *operations.Call, req *operations.Outside[body]) (*noted, error) {
		rows, _, err := h.DB.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 1})
		if err != nil {
			return nil, err
		}
		if err := operations.NameActors(ctx, h.DB, rows); err != nil {
			return nil, err
		}
		if err := h.DB.Change(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, h.DB.Dialect.Rebind(`INSERT INTO sample_notes (activity_id, note) VALUES (?, ?) ON CONFLICT DO NOTHING`), rows[0].ID, req.Body.Note+o.Note)
			return err
		}); err != nil {
			return nil, err
		}
		notes.Inc()
		out := &noted{By: rows[0].ActorName}
		return out, h.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sample_notes), leaders, restored FROM sample_state`).
			Scan(&out.Notes, &out.Leaders, &out.Restored)
	})
	h.Routes.POST("/api/v1/admin/sample/notes", h.RBAC.RequireAuth(), func(c *gin.Context) {
		var b body
		_ = c.ShouldBindJSON(&b)
		out, err := note.Do(c.Request.Context(), api.CallerOf(c), &operations.Outside[body]{Body: b, On: operations.Scope{Server: true}})
		if err != nil {
			api.WriteError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	h.Checks.Add("sample:notes", func(ctx context.Context) ([]checks.Check, error) {
		var n int
		err := h.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sample_notes`).Scan(&n)
		return []checks.Check{{
			Name: "sample:notes", State: checks.Warning, Reason: checks.Text{Code: "sample:many", Values: map[string]any{"count": n}},
		}}, err
	})
	h.Checks.Add("sample:down", func(context.Context) ([]checks.Check, error) { return nil, errors.New("it is down") })
	people(h)
	return nil
}

type who struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// people signs in whoever has a name, and takes the access of a user away.
func people(h server.Host) {
	ops := h.Operations
	signIn := operations.Define(ops, operations.Spec{
		Name: "sample_sign_in", Action: authz.Public, Reach: operations.ReachNoHosts, SideEffect: operations.Additive,
		Audit: &operations.AuditSpec{Category: storage.CategoryAuth, Action: "user.login"},
	}, func(ctx context.Context, c *operations.Call, req *operations.Outside[who]) (*operations.NewSession, error) {
		c.SetMeta("method", "sample")
		if req.Body.Name == "" {
			c.SignInFailed("sample_no_name", "no name")
			ops.RefusedByAddress(c, "no name")
			return nil, operations.Errorf(apierror.CodeForbidden, "no name")
		}
		u, err := h.DB.Users().GetByUsername(ctx, req.Body.Name)
		if errors.Is(err, storage.ErrNotFound) {
			u, err = ops.CreateViewer(ctx, uuid.NewString(), req.Body.Name)
		}
		if err != nil {
			return nil, err
		}
		return ops.SignInKnown(ctx, c, operations.KnownPerson{UserID: u.ID, Code: req.Body.Code})
	})
	h.Routes.POST("/api/v1/auth/sample", api.LimitAddresses(5), func(c *gin.Context) {
		var b who
		_ = c.ShouldBindJSON(&b)
		out, err := signIn.Do(c.Request.Context(), api.PublicCallerOf(c), &operations.Outside[who]{Body: b})
		if err != nil {
			api.WriteError(c, err)
			return
		}
		c.JSON(http.StatusOK, api.SessionAnswer(out))
	})

	end := operations.Define(ops, operations.Spec{
		Name: "sample_out", Action: authz.AdminUsers, Reach: operations.ReachNoHosts, SideEffect: operations.Destructive,
		Audit: &operations.AuditSpec{Category: storage.CategoryAuth, Action: "sample.out"},
	}, func(ctx context.Context, c *operations.Call, req *operations.Outside[who]) (*operations.Done, error) {
		u, err := h.DB.Users().GetByUsername(ctx, req.Body.Name)
		if err != nil {
			return nil, err
		}
		if err := ops.ConfirmUser(ctx, c, u.ID, operations.Proof{}); err != nil {
			return nil, err
		}
		err = h.DB.Change(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, h.DB.Dialect.Rebind(`INSERT INTO sample_out (user_id) VALUES (?)`), u.ID)
			return err
		})
		h.UserChanged(u.ID)
		return &operations.Done{}, err
	})
	h.Routes.POST("/api/v1/admin/sample/out", h.RBAC.RequireAuth(), func(c *gin.Context) {
		var b who
		_ = c.ShouldBindJSON(&b)
		out, err := end.Do(c.Request.Context(), api.CallerOf(c), &operations.Outside[who]{Body: b, On: operations.Scope{Server: true}})
		if err != nil {
			api.WriteError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}
