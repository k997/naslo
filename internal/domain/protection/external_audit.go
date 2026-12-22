package protection

import (
	"context"
	"database/sql"
	"net/url"
	"strings"

	"naslo/internal/errs"
)

const (
	ExternalRepoAuditSourceAPI      = "API"
	externalRepoAuditSourceUnknown  = "UNKNOWN"
	externalRepoAuditActionRegister = "protection.external.register"
	externalRepoAuditActionRemove   = "protection.external.remove"
	externalRepoAuditActionVerify   = "protection.external.verify"
	externalRepoAuditResultOK       = "OK"
)

// ExternalRepoAuditEvent is the narrow, transaction-scoped audit payload
// passed to the composition-root adapter. The protection domain owns the
// lifecycle facts; the audit domain owns persistence vocabulary.
type ExternalRepoAuditEvent struct {
	Source  string
	ActorID string
	Action  string
	Target  string
	Result  string
	Details map[string]string
}

// ExternalRepoAuditAppender keeps the protection domain independent from
// the audit domain while allowing registry changes and their audit rows to
// commit in the same SQLite transaction.
type ExternalRepoAuditAppender interface {
	AppendExternalRepoAuditTx(context.Context, *sql.Tx, ExternalRepoAuditEvent) error
}

func externalRepoAuditContext(callers []ExternalRepoAuditContext, action string) ExternalRepoAuditContext {
	caller := ExternalRepoAuditContext{Source: externalRepoAuditSourceUnknown}
	if len(callers) != 0 {
		caller = callers[0]
	}
	if caller.Source == "" {
		caller.Source = externalRepoAuditSourceUnknown
	}
	caller.Action = action
	return caller
}

func appendExternalRepoAuditTx(ctx context.Context, tx *sql.Tx, appender ExternalRepoAuditAppender, caller ExternalRepoAuditContext, entry ExternalRepoEntry) error {
	if appender == nil {
		return errs.E(errs.CodeInternal, "protection: external repository audit appender is not wired")
	}
	return appender.AppendExternalRepoAuditTx(ctx, tx, ExternalRepoAuditEvent{
		Source:  caller.Source,
		ActorID: caller.ActorID,
		Action:  caller.Action,
		Target:  entry.UID,
		Result:  externalRepoAuditResultOK,
		Details: map[string]string{
			"engine":          entry.Engine,
			"location_origin": externalRepoLocationOrigin(entry.Location),
		},
	})
}

// externalRepoLocationOrigin retains only the endpoint origin. It deliberately
// drops path, query, fragment and user information because SFTP/S3 locations
// can carry repository and credential-shaped material in those components.
func externalRepoLocationOrigin(location string) string {
	if strings.HasPrefix(location, "/") {
		return "file"
	}
	if strings.HasPrefix(location, "s3:") {
		rest := strings.TrimPrefix(location, "s3:")
		if nested, err := url.Parse(rest); err == nil && nested.Host != "" {
			return "s3://" + nested.Host
		}
		if authority := strings.SplitN(rest, "/", 2)[0]; authority != "" {
			if nested, err := url.Parse("//" + authority); err == nil && nested.Host != "" {
				return "s3://" + nested.Host
			}
		}
		return "s3"
	}
	parsed, err := url.Parse(location)
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return parsed.Scheme + "://" + parsed.Host
	}
	if err == nil && parsed.Scheme != "" {
		return parsed.Scheme
	}
	return "unknown"
}
