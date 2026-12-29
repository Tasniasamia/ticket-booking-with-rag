
package email

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ticketBooking/internal/config"
)

const brevoAPIURL = "https://api.brevo.com/v3/smtp/email"

type EmailService struct {
	apiKey    string
	fromEmail string
	fromName  string
	client    *http.Client
}

func NewEmailService(cfg config.Config) *EmailService {
	return &EmailService{
		apiKey:    cfg.BrevoAPIKey,
		fromEmail: cfg.BrevoFromEmail,
		fromName:  cfg.BrevoFromName,
		client: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

// SendOTP sends an OTP verification email.
func (s *EmailService) SendOTP(
	toEmail string,
	otp string,
	reason string,
) error {

	subject := "Your Verification OTP"

	body := fmt.Sprintf(
		"Your OTP is: %s\n\n"+
			"This OTP is valid for 2 minutes.\n"+
			"Do not share this code with anyone.\n\n"+
			"Reason: %s",
		otp,
		reason,
	)

	return s.Send(toEmail, subject, body)
}

// Send sends a general email using Brevo API.
func (s *EmailService) Send(
	toEmail string,
	subject string,
	body string,
) error {

	if s.apiKey == "" {
		return fmt.Errorf("Brevo API key is not configured")
	}

	if s.fromEmail == "" {
		return fmt.Errorf("Brevo sender email is not configured")
	}

	if toEmail == "" {
		return fmt.Errorf("recipient email is required")
	}

	if subject == "" {
		return fmt.Errorf("email subject is required")
	}

	payload := map[string]interface{}{
		"sender": map[string]string{
			"name":  s.fromName,
			"email": s.fromEmail,
		},
		"to": []map[string]string{
			{"email": toEmail},
		},
		"subject":     subject,
		"textContent": body,
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf(
			"failed to encode Brevo email payload: %w",
			err,
		)
	}

	req, err := http.NewRequest(
		http.MethodPost,
		brevoAPIURL,
		bytes.NewBuffer(jsonData),
	)
	if err != nil {
		return fmt.Errorf(
			"failed to create Brevo request: %w",
			err,
		)
	}

	req.Header.Set("api-key", s.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf(
			"failed to send email via Brevo: %w",
			err,
		)
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf(
			"failed to read Brevo response: %w",
			err,
		)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf(
			"Brevo API error (status %d): %s",
			resp.StatusCode,
			strings.TrimSpace(string(responseBody)),
		)
	}

	return nil
}
