package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
)

func (s *Session) pswImpl(username, password, loginDomain, graphCheckCode string) (int, error) {
	N, ok := new(big.Int).SetString(s.pubKey, 16)
	if !ok {
		return 0, fmt.Errorf("invalid RSA public key modulus")
	}
	E, err := strconv.Atoi(s.pubKeyExp)
	if err != nil || E <= 0 {
		return 0, fmt.Errorf("invalid RSA public key exponent %q", s.pubKeyExp)
	}
	pub := &rsa.PublicKey{N: N, E: E}

	msg := []byte(password + "_" + s.antiReplayRand)
	cipherBytes, err := encryptPKCS1v15Chunks(pub, msg)
	if err != nil {
		return 0, err
	}
	encryptedPwd := hex.EncodeToString(cipherBytes)

	s.username = username + "@" + loginDomain
	data := map[string]interface{}{
		"username":    s.username,
		"password":    encryptedPwd,
		"rememberPwd": "0",
	}

	if graphCheckCode != "" {
		data["graphCheckCode"] = graphCheckCode
	}
	return s.submitLogin("auth/psw", data)
}

func (s *Session) submitLogin(service string, payload any) (int, error) {
	var result struct {
		Code    *int
		Message string
		Data    struct {
			Ticket               string
			GraphCheckCodeEnable int
		}
	}
	if err := s.request("/passport/v1/"+service, nil, payload, &result); err != nil {
		return 0, err
	}
	if result.Data.GraphCheckCodeEnable == 1 {
		return 1, nil
	}
	if result.Code == nil {
		return 0, fmt.Errorf("missing authentication status code")
	}
	if *result.Code != 0 {
		return 0, fmt.Errorf("authentication failed with code %d: %s", *result.Code, result.Message)
	}
	if service != "public/sendSms" {
		if result.Data.Ticket == "" {
			return 0, fmt.Errorf("authentication succeeded without a ticket")
		}
		s.ticket = result.Data.Ticket
	}
	return result.Data.GraphCheckCodeEnable, nil
}

func encryptPKCS1v15Chunks(pub *rsa.PublicKey, plaintext []byte) ([]byte, error) {
	maxChunkSize := pub.Size() - 11
	if maxChunkSize <= 0 {
		return nil, fmt.Errorf("RSA public key is too small")
	}

	ciphertext := make([]byte, 0, ((len(plaintext)+maxChunkSize-1)/maxChunkSize)*pub.Size())
	for len(plaintext) > 0 {
		chunkSize := min(len(plaintext), maxChunkSize)
		chunk, err := rsa.EncryptPKCS1v15(rand.Reader, pub, plaintext[:chunkSize])
		if err != nil {
			return nil, err
		}
		ciphertext = append(ciphertext, chunk...)
		plaintext = plaintext[chunkSize:]
	}
	return ciphertext, nil
}
