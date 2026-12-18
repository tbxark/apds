// Package udid implements the identification step of the iOS Profile Service.
package udid

import (
	"bytes"
	"errors"
	"regexp"

	"github.com/google/uuid"
	"github.com/smallstep/pkcs7"
	"howett.net/plist"
)

// Profile requests only the device identifier. It contains no management payload.
func Profile(callback, challenge, organization, lang string) ([]byte, error) {
	name := "Get my UDID"
	description := "Send this device's UDID to the server to display it in Safari."
	if lang == "zh" {
		name = "获取我的 UDID"
		description = "将本机的 UDID 发送到服务器，在 Safari 中显示。"
	}
	profileID := uuid.NewString()
	return plist.Marshal(map[string]any{
		"PayloadType":         "Profile Service",
		"PayloadVersion":      1,
		"PayloadUUID":         profileID,
		"PayloadIdentifier":   "com.tbxark.apds.udid." + profileID,
		"PayloadOrganization": organization,
		"PayloadDisplayName":  name,
		"PayloadDescription":  description,
		"PayloadContent": map[string]any{
			"URL":              callback,
			"Challenge":        challenge,
			"DeviceAttributes": []string{"UDID"},
		},
	}, plist.XMLFormat)
}

var identifier = regexp.MustCompile(`(?i)^([0-9a-f]{40}|[0-9a-f]{8}-[0-9a-f]{16})$`)

// Parse checks CMS integrity against the included signer. The value is for
// display only. This does not establish Apple trust or authenticate a device.
func Parse(raw []byte) (challenge, id string, ok bool) {
	message, err := pkcs7.Parse(raw)
	if err != nil || message.GetOnlySigner() == nil || !validSignature(message) {
		return "", "", false
	}
	var attributes struct {
		Challenge string `plist:"CHALLENGE"`
		UDID      string
	}
	if !bytes.HasPrefix(bytes.TrimSpace(message.Content), []byte("<")) {
		return "", "", false
	}
	format, err := plist.Unmarshal(message.Content, &attributes)
	if err != nil || format != plist.XMLFormat || attributes.Challenge == "" || !identifier.MatchString(attributes.UDID) {
		return "", "", false
	}
	return attributes.Challenge, attributes.UDID, true
}

func validSignature(message *pkcs7.PKCS7) bool {
	err := message.Verify()
	if err == nil {
		return true
	}
	// Apple's OTA enrollment guide excludes legacy iPhone device certificate
	// dates. Retry the full signature check with only that date check relaxed.
	date, ok := errors.AsType[*pkcs7.SigningTimeNotValidError](err)
	signer := message.GetOnlySigner()
	if !ok || signer.Issuer.CommonName != "Apple iPhone Device CA" {
		return false
	}
	signer.NotBefore, signer.NotAfter = date.SigningTime, date.SigningTime
	return message.Verify() == nil
}
