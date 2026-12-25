package sources

import (
	"context"
	"errors"
	"net/http"

	"app/api"
	"app/engine/failure"
	"app/engine/network"
	"app/engine/phpjson"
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

	reason := transport.ReasonOf(err)
	_, entering := errors.AsType[*transport.ConnectError](err)
	// Over HTTP the credentials go with each query.
	entering = entering || reason == transport.AuthFailed
	explained := api.Fail(http.StatusUnprocessableEntity, api.QueryFailed, "The query failed to execute.")
	switch {
	case entering:
		explained = api.Fail(http.StatusBadGateway, api.DatasourceUnreachable, "Could not reach the data source.")
	case reason == transport.TimedOut:
		explained = api.Fail(http.StatusGatewayTimeout, api.QueryTimeout, "The query exceeded the execution time limit.")
	case reason == transport.AnswerTooLarge:
		explained.Message = "The answer is too large to show. Ask for fewer columns or rows."
	case reason == transport.CostLimit:
		explained = api.Fail(http.StatusUnprocessableEntity, api.QueryCostLimit, "The query would scan more data than this connection allows.")
	}

	details := &phpjson.Map{}
	if entering {
		reason = ""
	}
	switch reason {
	case transport.TimedOut, transport.CostLimit, transport.AnswerTooLarge, transport.UnknownColumn, transport.PermissionDenied, transport.SyntaxError:
		details.Set("hint", string(reason))
	}
	if d.mayReadErrors(ctx) {
		details.Set("driverMessage", err.Error())
	}
	if details.Len() > 0 {
		explained.Details = details
	}

	return explained
}

func (d *Databases) mayReadErrors(ctx context.Context) bool {
	return d.settings.ExposeDriverErrors && tenant.Role(ctx).Includes(models.Admin)
}
