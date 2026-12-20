package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/TruongHoang2004/Hexta/services/publishing/internal/constant"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
)

func Tracer() gin.HandlerFunc {
	return func(c *gin.Context) {
		spanContext := trace.SpanContextFromContext(c.Request.Context())
		span := trace.SpanFromContext(c.Request.Context())
		span.SetName(fmt.Sprintf("[%s] %s", c.Request.Method, c.FullPath()))
		var traceId string
		if spanContext.TraceID().IsValid() {
			traceId = spanContext.TraceID().String()
		} else {
			traceIdByte := make([]byte, 16)
			rand.Read(traceIdByte)
			traceId = hex.EncodeToString(traceIdByte[:])
		}
		// Gin contexts only fall back to the request context when ContextWithFallback is enabled,
		// so store the trace ID on both for errors built from either context.
		c.Set(constant.TraceIdName, traceId)
		traceContext := context.WithValue(c.Request.Context(), constant.TraceIdName, traceId)
		ctxMetaData := metadata.AppendToOutgoingContext(traceContext, []string{constant.TraceIdName, traceId}...)
		c.Request = c.Request.WithContext(ctxMetaData)
		c.Next()
	}
}
