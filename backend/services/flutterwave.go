package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"betelite-go/config"
)

// Flutterwave v3 API: checkout, verification, payouts. Amounts in the API are
// in major units (₦12.50 = 12.5); everything else in the app uses minor units.

var flutterwaveHTTP = &http.Client{Timeout: 25 * time.Second}

// Render sends from many changing addresses, so Flutterwave's IP whitelist
// can't keep up. With FLUTTERWAVE_PROXY_URL set, every Flutterwave call goes
// through one small relay server with a fixed address (see ops/flutterwave-relay).
var flutterwaveOnce sync.Once

func fwHTTP() *http.Client {
	flutterwaveOnce.Do(func() {
		if c := proxyClient(25 * time.Second); c != nil {
			flutterwaveHTTP = c
		}
	})
	return flutterwaveHTTP
}

// FlutterwaveRelay reports whether Flutterwave calls go through the fixed-address relay.
func FlutterwaveRelay() bool { return config.Cfg.FlutterwaveProxyURL != "" }

// proxyClient is an HTTP client that goes through the relay (nil if none is set).
func proxyClient(timeout time.Duration) *http.Client {
	p := strings.TrimSpace(config.Cfg.FlutterwaveProxyURL)
	if p == "" {
		return nil
	}
	u, err := url.Parse(p)
	if err != nil || u.Host == "" {
		log.Printf("[FLUTTERWAVE] FLUTTERWAVE_PROXY_URL is not a valid address; calling Flutterwave directly")
		return nil
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyURL(u), IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 4}}
}

// FlutterwaveBlocked reports whether err means Flutterwave refused this server
// (IP whitelist) or couldn't be reached, as opposed to a real answer.
func FlutterwaveBlocked(err error) bool {
	if err == nil {
		return false
	}
	var ue *UserError
	return errors.Is(err, errFlutterwaveForbidden) || !errors.As(err, &ue)
}

// flutterwaveBaseURL is a variable so tests can point it at a fake server.
var flutterwaveBaseURL = "https://api.flutterwave.com/v3"

// FlutterwaveReady reports whether Flutterwave keys are configured.
func FlutterwaveReady() bool { return config.Cfg.FlutterwaveSecretKey != "" }

// FlutterwaveBalance is the available wallet balance transfers are paid
// from, in minor units, for a currency. Also a cheap "is the live key
// accepted?" check: an unapproved account answers with an error.
func FlutterwaveBalance(ctx context.Context, currency string) (int64, error) {
	var d struct {
		Currency  string  `json:"currency"`
		Available float64 `json:"available_balance"`
	}
	if err := flutterwave(ctx, "GET", "/balances/"+currency, nil, &d); err != nil {
		return 0, err
	}
	return int64(d.Available*100 + 0.5), nil
}

func flutterwave(ctx context.Context, method, path string, body any, out any) error {
	if !FlutterwaveReady() {
		return fmt.Errorf("flutterwave is not configured")
	}
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, flutterwaveBaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.Cfg.FlutterwaveSecretKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "CrestArena/1.0 (+https://crestarena.com)")
	resp, err := fwHTTP().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var env struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		snippet := strings.Join(strings.Fields(string(raw)), " ")
		if len(snippet) > 160 {
			snippet = snippet[:160]
		}
		log.Printf("[FLUTTERWAVE] %s %s: %d %s", method, path, resp.StatusCode, snippet)
		if resp.StatusCode == http.StatusForbidden {
			return errFlutterwaveForbidden
		}
		return fmt.Errorf("flutterwave %s: bad response (%d)", path, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusForbidden && env.Status != "success" {
		log.Printf("[FLUTTERWAVE] %s %s: 403 %s", method, path, env.Message)
		if strings.Contains(strings.ToLower(env.Message), "ip") || strings.Contains(strings.ToLower(env.Message), "whitelist") {
			return errFlutterwaveForbidden
		}
	}
	if env.Status != "success" {
		return &UserError{Status: 400, Msg: env.Message}
	}
	if out != nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

func toMajor(minor int64) float64 { return float64(minor) / 100 }
func toMinor(major float64) int64 { return int64(math.Round(major * 100)) }

// flutterwavePaymentOptions are the methods offered at checkout per currency.
func flutterwavePaymentOptions(currency string) string {
	if currency == "GHS" {
		return "card,mobilemoneyghana"
	}
	return "card,banktransfer,ussd"
}

// FlutterwaveInit starts a hosted checkout and returns its link.
func FlutterwaveInit(ctx context.Context, email, name string, amount int64, currency, reference, uid, redirectURL string) (string, error) {
	var data struct {
		Link string `json:"link"`
	}
	err := flutterwave(ctx, "POST", "/payments", map[string]any{
		"tx_ref":          reference,
		"amount":          toMajor(amount),
		"currency":        currency,
		"redirect_url":    redirectURL,
		"payment_options": flutterwavePaymentOptions(currency),
		"customer":        map[string]any{"email": email, "name": name},
		"customizations":  map[string]any{"title": "CrestArena", "description": "CrestArena wallet and membership"},
		"meta":            map[string]any{"user_id": uid},
	}, &data)
	return data.Link, err
}

// FlutterwaveVerify fetches the authoritative state of a payment by our reference.
// Status is normalised to Paystack's words: success, failed, abandoned (not finished).
func FlutterwaveVerify(ctx context.Context, reference string) (*PaystackTxn, error) {
	var d struct {
		Status   string  `json:"status"`
		TxRef    string  `json:"tx_ref"`
		Amount   float64 `json:"amount"`
		Currency string  `json:"currency"`
	}
	if err := flutterwave(ctx, "GET", "/transactions/verify_by_reference?tx_ref="+url.QueryEscape(reference), nil, &d); err != nil {
		if ue, ok := err.(*UserError); ok && strings.Contains(strings.ToLower(ue.Msg), "no transaction") {
			return &PaystackTxn{Status: "abandoned", Reference: reference}, nil
		}
		return nil, err
	}
	status := strings.ToLower(d.Status)
	switch status {
	case "successful":
		status = "success"
	case "failed", "cancelled":
		status = "failed"
	default:
		status = "abandoned"
	}
	return &PaystackTxn{Status: status, Reference: d.TxRef, Amount: toMinor(d.Amount), Currency: d.Currency}, nil
}

// GhanaMobileMoney are the networks Flutterwave pays out to in Ghana.
var GhanaMobileMoney = []Bank{
	{Name: "MTN Mobile Money", Code: "MTN", Type: "mobile_money"},
	{Name: "Telecel Cash", Code: "VODAFONE", Type: "mobile_money"},
	{Name: "AirtelTigo Money", Code: "TIGO", Type: "mobile_money"},
}

// FlutterwaveBanks lists payout destinations (Ghana: mobile money first, then banks).
func FlutterwaveBanks(ctx context.Context, currency string) ([]Bank, error) {
	country := "NG"
	if currency == "GHS" {
		country = "GH"
	}
	var raw []struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := flutterwave(ctx, "GET", "/banks/"+country, nil, &raw); err != nil {
		return nil, err
	}
	var out []Bank
	if currency == "GHS" {
		out = append(out, GhanaMobileMoney...)
	}
	for _, b := range raw {
		out = append(out, Bank{Name: b.Name, Code: b.Code, Type: "bank"})
	}
	return out, nil
}

// FlutterwaveResolve returns the account holder's name (Nigerian banks).
func FlutterwaveResolve(ctx context.Context, accountNumber, bankCode string) (string, error) {
	var d struct {
		AccountName string `json:"account_name"`
	}
	err := flutterwave(ctx, "POST", "/accounts/resolve", map[string]any{"account_number": accountNumber, "account_bank": bankCode}, &d)
	return d.AccountName, err
}

// errFlutterwaveForbidden: Flutterwave refused the request at the door,
// almost always because this server's address isn't on the IP whitelist.
var errFlutterwaveForbidden = errors.New("flutterwave refused this server (403)")

// FlutterwavePayout sends a transfer; the result arrives by webhook
// (transfer.completed) with our reference. Returns Flutterwave's transfer ID.
// A refusal at the door (403) is tried once more on a fresh connection, which
// is safe: Flutterwave rejects a second transfer with the same reference.
func FlutterwavePayout(ctx context.Context, currency, name, accountNumber, bankCode string, amount int64, reference, narration string) (string, error) {
	id, err := flutterwavePayoutOnce(ctx, currency, name, accountNumber, bankCode, amount, reference, narration)
	if errors.Is(err, errFlutterwaveForbidden) {
		fwHTTP().CloseIdleConnections()
		time.Sleep(2 * time.Second)
		id, err = flutterwavePayoutOnce(ctx, currency, name, accountNumber, bankCode, amount, reference, narration)
	}
	if errors.Is(err, errFlutterwaveForbidden) {
		ip := noteTransfer(ctx, true)
		if ip == "" {
			ip = "this server's address"
		}
		return "", &UserError{Status: 400, Msg: "Flutterwave refused the transfer because the server sent it from " + ip +
			", which isn't on your IP whitelist. Add " + ip + " in Flutterwave → Settings → IP Whitelisting, then approve again. Or pay by bank transfer and use \"Mark as paid\"."}
	}
	if err == nil {
		noteTransfer(ctx, false)
	}
	return id, err
}

func flutterwavePayoutOnce(ctx context.Context, currency, name, accountNumber, bankCode string, amount int64, reference, narration string) (string, error) {
	var d struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	err := flutterwave(ctx, "POST", "/transfers", map[string]any{
		"account_bank":     bankCode,
		"account_number":   accountNumber,
		"amount":           toMajor(amount),
		"currency":         currency,
		"debit_currency":   currency,
		"beneficiary_name": name,
		"reference":        reference,
		"narration":        narration,
	}, &d)
	return fmt.Sprint(d.ID), err
}
