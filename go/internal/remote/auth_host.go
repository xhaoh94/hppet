//go:build amd64 && (windows || (linux && !android && hppet_remote))

package remote

import (
	"crypto/tls"
	"encoding/json"
	"errors"

	"github.com/bytemare/opaque"
)

// PasswordRecord is local to the host. Only its sealed form
// may be persisted or sent to the worker. Registration never uses the network.
type PasswordRecord struct {
	Keys, ID, Record []byte
}

func RegisterPassword(password []byte) ([]byte, error) {
	if err := ValidatePassword(string(password)); err != nil {
		return nil, err
	}
	cfg := opaque.DefaultConfiguration()
	server, err := cfg.Server()
	if err != nil {
		return nil, err
	}
	private, public := cfg.KeyGen()
	keys := &opaque.ServerKeyMaterial{PrivateKey: private, PublicKeyBytes: public.Encode(), Identity: []byte(serverName), OPRFGlobalSeed: cfg.GenerateOPRFSeed()}
	defer keys.Flush()
	if err = server.SetKeyMaterial(keys); err != nil {
		return nil, err
	}
	client, err := cfg.Client()
	if err != nil {
		return nil, err
	}
	defer client.ClearState()
	request, err := client.RegistrationInit(password)
	if err != nil {
		return nil, err
	}
	id := opaque.RandomBytes(32)
	reply, err := server.RegistrationResponse(request, id, nil)
	if err != nil {
		return nil, err
	}
	record, export, err := client.RegistrationFinalize(reply, []byte(viewerName), []byte(serverName))
	clear(export)
	if err != nil {
		return nil, err
	}
	r := PasswordRecord{Keys: keys.Encode(), ID: id, Record: record.Serialize()}
	defer clear(r.Keys)
	defer clear(r.Record)
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	return protect(data, true)
}

func LoadPassword(sealed []byte) (*PasswordRecord, error) {
	data, err := protect(sealed, false)
	if err != nil {
		return nil, errors.New("无法读取本机访问密码，请重新设置")
	}
	defer clear(data)
	var r PasswordRecord
	if json.Unmarshal(data, &r) != nil || len(r.ID) != 32 || len(r.Keys) == 0 || len(r.Record) == 0 {
		return nil, errors.New("访问凭据无效，请重新设置")
	}
	return &r, nil
}

func (r *PasswordRecord) Authenticate(c *tls.Conn, reader Reader, first Message) error {
	if r == nil || first.Type != "login" || len(first.Proof) == 0 {
		return ErrAuthentication
	}
	cfg, err := channelConfig(c)
	if err != nil {
		return err
	}
	server, err := cfg.Server()
	if err != nil {
		return err
	}
	// Decode separate key material for each simultaneous login.
	raw := append([]byte(nil), r.Keys...)
	defer clear(raw)
	keys, err := cfg.DecodeServerKeyMaterial(raw)
	if err != nil {
		return err
	}
	defer keys.Flush()
	if err = server.SetKeyMaterial(keys); err != nil {
		return err
	}
	record, err := server.Deserialize.RegistrationRecord(append([]byte(nil), r.Record...))
	if err != nil {
		return err
	}
	req, err := server.Deserialize.KE1(first.Proof)
	if err != nil {
		return ErrAuthentication
	}
	challenge, output, err := server.GenerateKE2(req, &opaque.ClientRecord{
		RegistrationRecord: record, CredentialIdentifier: r.ID, ClientIdentity: []byte(viewerName),
	})
	if err != nil {
		return ErrAuthentication
	}
	defer clear(output.SessionSecret)
	defer clear(output.ClientMAC)
	if err = json.NewEncoder(c).Encode(Message{Type: "challenge", Proof: challenge.Serialize()}); err != nil {
		return err
	}
	proof, err := reader.Next()
	if err != nil || proof.Type != "verify" {
		return ErrAuthentication
	}
	final, err := server.Deserialize.KE3(proof.Proof)
	if err != nil || server.LoginFinish(final, output.ClientMAC) != nil {
		return ErrAuthentication
	}
	return nil
}
