package rag

import (
	"errors"
	"net/http"
	"strconv"

	"ticketBooking/internal/httpresponse"
	"ticketBooking/internal/rag/dto"
	"ticketBooking/internal/utils/query"

	"github.com/labstack/echo/v5"
)

type Handler struct {
	svc             *Service
	disabledMessage string
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc, disabledMessage: "RAG is disabled."}
}

func NewDisabledHandler(message string) *Handler {
	if message == "" {
		message = "RAG is disabled."
	}
	return &Handler{disabledMessage: message}
}

func success(c *echo.Context, status int, message string, data any) error {
	return c.JSON(status, httpresponse.Success{
		Success:    true,
		StatusCode: status,
		Message:    message,
		Data:       data,
	})
}

func respondError(c *echo.Context, err error, includeDetails bool) error {
	status := http.StatusInternalServerError
	message := "Something went wrong."
	details := ""

	var rateErr *RateLimitError
	switch {
	case errors.As(err, &rateErr):
		status = http.StatusTooManyRequests
		message = "Too many requests. Please wait a moment and try again."
		if retry := int(rateErr.RetryAfter.Seconds() + 0.5); retry > 0 {
			c.Response().Header().Set("Retry-After", strconv.Itoa(retry))
		}
	case errors.Is(err, ErrInvalidInput):
		status = http.StatusBadRequest
		message = err.Error()
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
		message = "Document not found."
	case errors.Is(err, ErrDisabled):
		status = http.StatusServiceUnavailable
		message = err.Error()
	case errors.Is(err, ErrUpstream):
		status = http.StatusBadGateway
		message = "The assistant is temporarily unavailable. Please try again later."
		if includeDetails {
			message = "AI provider request failed. Please try again later."
			details = truncateRunes(err.Error(), 500)
		}
	default:
		if includeDetails {
			details = truncateRunes(err.Error(), 500)
		}
	}
	if includeDetails && details == "" && status >= 500 {
		details = truncateRunes(err.Error(), 500)
	}
	return c.JSON(status, httpresponse.Error{
		Success:      false,
		StatusCode:   status,
		Error:        true,
		ErrorMessage: message,
		ErrorDetails: details,
	})
}

func (h *Handler) disabled(c *echo.Context) error {
	return c.JSON(http.StatusServiceUnavailable, httpresponse.Error{
		Success:      false,
		StatusCode:   http.StatusServiceUnavailable,
		Error:        true,
		ErrorMessage: h.disabledMessage,
	})
}

func parseID(c *echo.Context) (uint, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return 0, invalidInput("invalid document id")
	}
	return uint(id), nil
}

// Status is public and safe: it exposes no keys or provider URLs.
func (h *Handler) Status(c *echo.Context) error {
	if h.svc == nil {
		return c.JSON(http.StatusOK, httpresponse.Success{
			Success:    true,
			StatusCode: http.StatusOK,
			Message:    "RAG status",
			Data: &dto.StatusResponse{
				Enabled:    false,
				Configured: false,
				Message:    h.disabledMessage,
			},
		})
	}
	res, err := h.svc.Status(c.Request().Context())
	if err != nil {
		return respondError(c, err, false)
	}
	return success(c, http.StatusOK, "RAG status", res)
}

func (h *Handler) Chat(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	var req dto.ChatRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, httpresponse.Error{
			Success: false, StatusCode: http.StatusBadRequest, Error: true,
			ErrorMessage: "Invalid request body", ErrorDetails: truncateRunes(err.Error(), 200),
		})
	}
	res, err := h.svc.Chat(c.Request().Context(), &req, c.RealIP())
	if err != nil {
		return respondError(c, err, false)
	}
	return success(c, http.StatusOK, "Answer generated successfully", res)
}

func (h *Handler) ListDocuments(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	res, err := h.svc.ListDocuments(c.Request().Context(), query.Parse(c))
	if err != nil {
		return respondError(c, err, true)
	}
	return success(c, http.StatusOK, "Documents fetched successfully", res)
}

func (h *Handler) CreateDocument(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	var req dto.CreateDocumentRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, httpresponse.Error{
			Success: false, StatusCode: http.StatusBadRequest, Error: true,
			ErrorMessage: "Invalid request body", ErrorDetails: truncateRunes(err.Error(), 200),
		})
	}
	var createdBy *uint
	if v, ok := c.Get("user_id").(uint); ok {
		createdBy = &v
	}
	res, err := h.svc.CreateDocument(c.Request().Context(), createdBy, &req)
	if err != nil {
		if res != nil {
			// Document was persisted in "failed" status so the admin can reindex it.
			// Return the document payload (202) together with a clear message.
			return c.JSON(http.StatusAccepted, httpresponse.Success{
				Success:    true,
				StatusCode: http.StatusAccepted,
				Message:    "Document saved but indexing failed. Use reindex to retry. Details: " + truncateRunes(err.Error(), 300),
				Data:       res,
			})
		}
		return respondError(c, err, true)
	}
	return success(c, http.StatusCreated, "Document indexed successfully", res)
}

func (h *Handler) DeleteDocument(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	id, err := parseID(c)
	if err != nil {
		return respondError(c, err, true)
	}
	if err := h.svc.DeleteDocument(c.Request().Context(), id); err != nil {
		return respondError(c, err, true)
	}
	return success(c, http.StatusOK, "Document deleted successfully", nil)
}

func (h *Handler) ReindexDocument(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	id, err := parseID(c)
	if err != nil {
		return respondError(c, err, true)
	}
	res, err := h.svc.ReindexDocument(c.Request().Context(), id)
	if err != nil {
		if res != nil {
			return c.JSON(http.StatusAccepted, httpresponse.Success{
				Success:    true,
				StatusCode: http.StatusAccepted,
				Message:    "Reindex attempted but failed. Details: " + truncateRunes(err.Error(), 300),
				Data:       res,
			})
		}
		return respondError(c, err, true)
	}
	return success(c, http.StatusOK, "Document reindexed successfully", res)
}

func (h *Handler) Sync(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	res, err := h.svc.Sync(c.Request().Context())
	if err != nil {
		return respondError(c, err, true)
	}
	return success(c, http.StatusOK, "Content sync completed", res)
}

func (h *Handler) TestRetrieval(c *echo.Context) error {
	if h.svc == nil {
		return h.disabled(c)
	}
	var req dto.RetrievalRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, httpresponse.Error{
			Success: false, StatusCode: http.StatusBadRequest, Error: true,
			ErrorMessage: "Invalid request body", ErrorDetails: truncateRunes(err.Error(), 200),
		})
	}
	res, err := h.svc.TestRetrieval(c.Request().Context(), &req)
	if err != nil {
		return respondError(c, err, true)
	}
	return success(c, http.StatusOK, "Retrieval completed", res)
}
