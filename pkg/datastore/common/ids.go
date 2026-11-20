package common

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"

	"github.com/btcsuite/btcutil/base58"
	"github.com/partite-ai/mesh/pkg/errors"
)

type EntityID[T any] int64

// An EncodedID is an EntityID[T] as it is shown outside the database: the
// prefix registered for T, then the ID, encrypted.
type EncodedID[T any] string

func (id EntityID[T]) Encode() EncodedID[T] {
	var block [16]byte
	binary.BigEndian.PutUint64(block[:], uint64(id))

	var encrypted [18]byte
	idCipher.Encrypt(encrypted[2:], block[:])

	encoded := base58.Encode(encrypted[:])
	prefix, ok := idPrefixesByType.Load(reflect.TypeFor[T]())
	if !ok {
		panic(fmt.Sprintf("type %s is not registered", reflect.TypeFor[T]().String()))
	}
	return EncodedID[T](prefix.(string) + "_" + encoded)
}

func (id EntityID[T]) ExternalRepresentation() string {
	return string(id.Encode())
}

func (id *EntityID[T]) UnmarshalGQL(v interface{}) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("entity id must be a string")
	}

	idval, err := ParseID[T](s)
	if err != nil {
		return err
	}
	*id = idval
	return nil
}

func (id EntityID[T]) MarshalGQL(w io.Writer) {
	fmt.Fprintf(w, "%q", id.ExternalRepresentation())
}

func (id EncodedID[T]) Decode() (EntityID[T], error) {
	return ParseID[T](string(id))
}

func (id *EncodedID[T]) UnmarshalGQL(v interface{}) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("entity id must be a string")
	}

	encoded, err := ParseEncodedID[T](s)
	if err != nil {
		return err
	}
	*id = encoded
	return nil
}

func (id EncodedID[T]) MarshalGQL(w io.Writer) {
	fmt.Fprintf(w, "%q", string(id))
}

// ParseEncodedID checks that encoded has the prefix registered for T and the
// length of an encoded ID. It doesn't decode the ID, so it accepts an ID
// encoded with another key.
func ParseEncodedID[T any](encoded string) (EncodedID[T], error) {
	if _, err := encryptedIDOf[T](encoded); err != nil {
		return "", err
	}
	return EncodedID[T](encoded), nil
}

func ParseID[T any](externalRepr string) (EntityID[T], error) {
	encrypted, err := encryptedIDOf[T](externalRepr)
	if err != nil {
		return 0, err
	}

	// Flags are currently not used and reserved for future use
	flags := encrypted[0:2]
	_ = flags

	var block [16]byte
	idCipher.Decrypt(block[:], encrypted[2:])

	// Encode leaves the last 8 bytes of the block zero. Any other value means
	// the id was encrypted with a different key, or was changed.
	if binary.BigEndian.Uint64(block[8:]) != 0 {
		return 0, errors.Enhanced(
			fmt.Errorf("invalid id: wrong key or corrupted"),
		).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid id")
	}

	return (EntityID[T])(binary.BigEndian.Uint64(block[:])), nil
}

// encryptedIDOf returns the encrypted bytes of an encoded ID of a T, after
// checking its prefix and length.
func encryptedIDOf[T any](encoded string) ([]byte, error) {
	expectedPrefix, ok := idPrefixesByType.Load(reflect.TypeFor[T]())
	if !ok {
		return nil, errors.Enhanced(
			fmt.Errorf("type %s is not registered", reflect.TypeFor[T]().String()),
		).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid id")
	}

	prefix, rest, ok := strings.Cut(encoded, "_")
	if !ok {
		return nil, errors.Enhanced(
			fmt.Errorf("invalid id: missing prefix"),
		).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid id")
	}

	if prefix != expectedPrefix {
		return nil, errors.Enhanced(
			fmt.Errorf("expected an id with prefix %v, but got an id with prefix %s", expectedPrefix, prefix),
		).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid id")
	}

	encrypted := base58.Decode(rest)
	if len(encrypted) != 18 {
		return nil, errors.Enhanced(
			fmt.Errorf("invalid id: incorrect length"),
		).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid id")
	}
	return encrypted, nil
}

var defaultIdKey [16]byte = [16]byte{
	0x98, 0x8e, 0x88, 0x7a, 0x1b, 0x44, 0xbe, 0x5c,
	0xfd, 0x92, 0xac, 0xcc, 0x96, 0xa3, 0x0f, 0x1f,
}

var idCipher cipher.Block = func() cipher.Block {
	newCipher, err := aes.NewCipher(defaultIdKey[:])
	if err != nil {
		panic(err)
	}
	return newCipher
}()

var idTypesByPrefix sync.Map
var idPrefixesByType sync.Map

func SetIDKey(key [16]byte) {
	newCipher, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	idCipher = newCipher
}

func RegisterIDType[T any](prefix string) {
	typ := reflect.TypeFor[T]()
	if _, wasPresent := idTypesByPrefix.Swap(prefix, typ); wasPresent {
		panic(fmt.Sprintf("Duplicate registration for type %s, prefix %s", typ.String(), prefix))
	}

	if _, wasPresent := idPrefixesByType.Swap(typ, prefix); wasPresent {
		panic(fmt.Sprintf("Duplicate registration for type %s, prefix %s", typ.String(), prefix))
	}
}
