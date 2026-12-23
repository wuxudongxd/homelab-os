package httpx

import "net/http"

// Canonical error codes returned in JSON API error payloads.
const (
	CodeBadRequest            = "bad_request"
	CodeInvalidJSON           = "invalid_json"
	CodePayloadTooLarge       = "payload_too_large"
	CodeMethodNotAllowed      = "method_not_allowed"
	CodeUnauthorized          = "unauthorized"
	CodeForbidden             = "forbidden"
	CodeNotFound              = "not_found"
	CodeConflict              = "conflict"
	CodeGone                  = "gone"
	CodeRateLimited           = "rate_limited"
	CodeBusy                  = "busy"
	CodePreconditionRequired  = "precondition_required"
	CodeServiceUnavailable    = "service_unavailable"
	CodeBadGateway            = "bad_gateway"
	CodeGatewayTimeout        = "gateway_timeout"
	CodeInternalError         = "internal_error"
	CodeSiteConfigCorrupt     = "site_config_corrupt"
	CodeUpstreamError         = "upstream_error"
	CodeConfirmRequired       = "confirm_required"
	CodePasswordChangeFailed  = "password_change_failed"
	CodeRewritesClosed        = "rewrites_closed"
	CodeRewritePending        = "rewrite_pending"
	CodeLimitReached          = "limit_reached"
	CodeUnsupportedIface      = "unsupported_iface"
	CodeUnavailable           = "unavailable"
	CodeSelectClient          = "select_client"
	CodeRollbackPending       = "rollback_pending"
	CodeRoamed                = "roamed"
	CodeRewriteRolledBack     = "rewrite_rolled_back"
	CodeProtectedDomain       = "protected_domain"
	CodeOperatorUnverified    = "operator_unverified"
	CodeLogoutFailed          = "logout_failed"
	CodeKernelError           = "kernel_error"
	CodeInvalidTicket         = "invalid_ticket"
	CodeInvalidDomain         = "invalid_domain"
	CodeInvalidDevice         = "invalid_device"
	CodeHistoryBudgetExceeded = "history_budget_exceeded"
	CodeGuardLost             = "guard_lost"
	CodeDisarmed              = "disarmed"
	CodeBedroomAP             = "bedroom_ap"
	CodeUnsupportedPlatform   = "unsupported_platform"
	CodeAuthProxyRequired     = "auth_proxy_required"
)

var canonicalErrorCodes = [...]string{
	CodeBadRequest,
	CodeInvalidJSON,
	CodePayloadTooLarge,
	CodeMethodNotAllowed,
	CodeUnauthorized,
	CodeForbidden,
	CodeNotFound,
	CodeConflict,
	CodeGone,
	CodeRateLimited,
	CodeBusy,
	CodePreconditionRequired,
	CodeServiceUnavailable,
	CodeBadGateway,
	CodeGatewayTimeout,
	CodeInternalError,
	CodeSiteConfigCorrupt,
	CodeUpstreamError,
	CodeConfirmRequired,
	CodePasswordChangeFailed,
	CodeRewritesClosed,
	CodeRewritePending,
	CodeLimitReached,
	CodeUnsupportedIface,
	CodeUnavailable,
	CodeSelectClient,
	CodeRollbackPending,
	CodeRoamed,
	CodeRewriteRolledBack,
	CodeProtectedDomain,
	CodeOperatorUnverified,
	CodeLogoutFailed,
	CodeKernelError,
	CodeInvalidTicket,
	CodeInvalidDomain,
	CodeInvalidDevice,
	CodeHistoryBudgetExceeded,
	CodeGuardLost,
	CodeDisarmed,
	CodeBedroomAP,
	CodeUnsupportedPlatform,
	CodeAuthProxyRequired,
}

func init() {
	for _, c := range AllErrorCodes() {
		if c == "" {
			panic("httpx: empty canonical error code")
		}
	}
}

// AllErrorCodes returns a copy of every canonical API error code.
func AllErrorCodes() []string {
	out := make([]string, len(canonicalErrorCodes))
	copy(out, canonicalErrorCodes[:])
	return out
}

// CodeForStatus maps an HTTP status code to its canonical API error code.
func CodeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return CodeBadRequest
	case http.StatusUnauthorized:
		return CodeUnauthorized
	case http.StatusForbidden:
		return CodeForbidden
	case http.StatusNotFound:
		return CodeNotFound
	case http.StatusMethodNotAllowed:
		return CodeMethodNotAllowed
	case http.StatusConflict:
		return CodeConflict
	case http.StatusGone:
		return CodeGone
	case http.StatusRequestEntityTooLarge:
		return CodePayloadTooLarge
	case http.StatusPreconditionRequired:
		return CodePreconditionRequired
	case http.StatusTooManyRequests:
		return CodeRateLimited
	case http.StatusNotImplemented:
		return CodeUnsupportedPlatform
	case http.StatusBadGateway:
		return CodeBadGateway
	case http.StatusServiceUnavailable:
		return CodeServiceUnavailable
	case http.StatusGatewayTimeout:
		return CodeGatewayTimeout
	default:
		if status >= http.StatusInternalServerError {
			return CodeInternalError
		}
		return CodeBadRequest
	}
}
