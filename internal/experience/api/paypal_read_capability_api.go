package api

import (
	"context"
	"errors"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type payPalProtectedReadCapabilityIssuer interface {
	WithProtectedPayPalReadCapability(context.Context, ownerauth.OwnerSession, execution.PayPalProtectedReadOperation, string, string, execution.PayPalReadOwnerSessionValidator) (context.Context, error)
}

func (h *Handler) withPayPalProtectedReadCapability(
	ctx context.Context,
	operation execution.PayPalProtectedReadOperation,
	target string,
) (context.Context, error) {
	if h == nil || ctx == nil {
		return nil, execution.ErrPayPalReadCapabilityUnavailable
	}
	session, ok := ctx.Value(activeOwnerSessionContextKey{}).(ownerauth.OwnerSession)
	if !ok || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, execution.ErrPayPalReadCapabilityUnavailable
	}
	issuer, ok := h.paypalIdentity.(payPalProtectedReadCapabilityIssuer)
	validator, validatorOK := h.ownerSessions.(execution.PayPalReadOwnerSessionValidator)
	if !ok || !validatorOK || validator == nil || validator.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()) != nil {
		return nil, execution.ErrPayPalReadCapabilityUnavailable
	}
	consentDigest := execution.PayPalReadConsentDigest(operation, target)
	if consentDigest == "" {
		return nil, execution.ErrPayPalReadCapabilityUnavailable
	}
	readContext, err := issuer.WithProtectedPayPalReadCapability(ctx, session, operation, target, consentDigest, validator)
	if err != nil {
		return nil, errors.Join(execution.ErrPayPalReadCapabilityUnavailable, err)
	}
	return readContext, nil
}
