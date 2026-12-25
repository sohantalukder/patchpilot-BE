package rpcx

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	commonv1 "github.com/sohantalukder/patchpilot/internal/gen/common/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// httpStatus is the HTTP status the Connect protocol sends for each code.
var httpStatus = map[connect.Code]int{
	connect.CodeCanceled: 499, connect.CodeUnknown: http.StatusInternalServerError, connect.CodeInvalidArgument: http.StatusBadRequest,
	connect.CodeDeadlineExceeded: http.StatusGatewayTimeout, connect.CodeNotFound: http.StatusNotFound, connect.CodeAlreadyExists: http.StatusConflict,
	connect.CodePermissionDenied: http.StatusForbidden, connect.CodeResourceExhausted: http.StatusTooManyRequests,
	connect.CodeFailedPrecondition: http.StatusBadRequest, connect.CodeAborted: http.StatusConflict, connect.CodeOutOfRange: http.StatusBadRequest,
	connect.CodeUnimplemented: http.StatusNotImplemented, connect.CodeInternal: http.StatusInternalServerError,
	connect.CodeUnavailable: http.StatusServiceUnavailable, connect.CodeDataLoss: http.StatusInternalServerError,
	connect.CodeUnauthenticated: http.StatusUnauthorized,
}

// envelope applies the response model (ADR-0018): every response's meta gets
// the request ID, and every error carries a common.v1.Problem detail with the
// same fields as a REST problem. Errors that aren't Connect errors become
// internal errors without their text.
func envelope() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			res, err := next(ctx, req)
			id := httpx.RequestID(ctx)
			if err != nil {
				return nil, withProblem(err, id)
			}
			if m, ok := res.Any().(proto.Message); ok {
				setMeta(m, id)
			}
			return res, nil
		}
	}
}

func setMeta(m proto.Message, requestID string) {
	r := m.ProtoReflect()
	fd := r.Descriptor().Fields().ByName("meta")
	if fd == nil || fd.Message() == nil || fd.Message().FullName() != "common.v1.Meta" {
		return
	}
	r.Set(fd, protoreflect.ValueOfMessage((&commonv1.Meta{RequestId: requestID}).ProtoReflect()))
}

func withProblem(err error, requestID string) error {
	ce := new(connect.Error)
	if !errors.As(err, &ce) {
		ce = connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	status := httpStatus[ce.Code()]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	p := &commonv1.Problem{Type: "about:blank", Title: http.StatusText(status), Status: int32(status), Code: ce.Code().String(), Detail: ce.Message(), RequestId: requestID}
	if d, derr := connect.NewErrorDetail(p); derr == nil {
		ce.AddDetail(d)
	}
	return ce
}
