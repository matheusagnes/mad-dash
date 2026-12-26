package sources

import (
	"context"
	"errors"
	"net/http"

	"app/api"
	"app/engine/failure"
	"app/engine/network"
	"app/engine/ordered"
	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// explain turns the failure of a database into one for the client. The words of the
// database can hold names, addresses and values, so only administrators get them.
func (d *Databases) explain(ctx context.Context, err error) error {
	if _, ok := errors.AsType[*api.Error](err); ok {
		return err
	}
	if _, ok := errors.AsType[*failure.Error](err); ok || errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, network.ErrPrivate) {
		return invalid("Data source resolves to a private or reserved network address.")
	}

	answer := kind(err)
	details := &ordered.Map{}
	if answer.hint != "" {
		details.Set("hint", answer.hint)
	}
	if d.MayReadErrors(ctx) {
		details.Set("driverMessage", err.Error())
	}
	explained := api.Fail(answer.status, answer.code, answer.message)
	if details.Len() > 0 {
		explained.Details = details
	}

	return explained
}

type answer struct {
	status              int
	code, message, hint string
}

// kind is what can be told to anybody of the failure of a database.
func kind(err error) answer {
	reason := transport.ReasonOf(err)
	_, entering := errors.AsType[*transport.ConnectError](err)
	switch {
	case entering || reason == transport.AuthFailed: // over HTTP the credentials go with each query
		return answer{http.StatusBadGateway, api.DatasourceUnreachable, "Could not reach the data source.", ""}
	case reason == transport.TimedOut:
		return answer{http.StatusGatewayTimeout, api.QueryTimeout, "The query exceeded the execution time limit.", string(reason)}
	case reason == transport.CostLimit:
		return answer{http.StatusUnprocessableEntity, api.QueryCostLimit, "The query would scan more data than this connection allows.", string(reason)}
	}
	failed := answer{http.StatusUnprocessableEntity, api.QueryFailed, "The query failed to execute.", ""}
	switch reason {
	case transport.AnswerTooLarge:
		failed.message, failed.hint = "The answer is too large to show. Ask for fewer columns or rows.", string(reason)
	case transport.TooManyDocuments:
		failed.message, failed.hint = "The question reads more documents of MongoDB than this server allows.", string(reason)
	case transport.UnknownColumn, transport.PermissionDenied, transport.SyntaxError:
		failed.hint = string(reason)
	}

	return failed
}

// MayReadErrors tells whether the member may see the words of the databases.
func (d *Databases) MayReadErrors(ctx context.Context) bool {
	return d.settings.ExposeDriverErrors && tenant.Role(ctx).Includes(models.Admin)
}
