package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"user-service/internal/storage"
)

// maxBodyBytes ограничивает размер тела запроса.
const maxBodyBytes = 1 << 20

// Ограничения полей повторяют схему User из контракта.
const (
	maxUsernameLen = 256
	maxNameLen     = 256
	maxEmailLen    = 320
	maxPhoneLen    = 32
)

var phonePattern = regexp.MustCompile(`^[0-9+() .-]+$`)

// Ошибки разбора тела запроса.
var (
	errNotJSON      = errors.New("request body must be a JSON object")
	errTrailingJSON = errors.New("request body must contain a single JSON object")
	errBodyTooLarge = errors.New("request body is too large")
)

// userInput - тело запроса POST и PUT. Указатели отличают отсутствующее поле
// от пустой строки, id игнорируется: его назначает база данных.
type userInput struct {
	ID        *int64  `json:"id"`
	Username  *string `json:"username"`
	FirstName *string `json:"firstName"`
	LastName  *string `json:"lastName"`
	Email     *string `json:"email"`
	Phone     *string `json:"phone"`
}

// forCreate проверяет тело запроса на создание: username обязателен,
// остальные поля необязательны.
func (in userInput) forCreate() (storage.User, error) {
	if in.Username == nil {
		return storage.User{}, errors.New(`field "username" is required`)
	}
	username, err := checkString("username", *in.Username, maxUsernameLen, notBlank)
	if err != nil {
		return storage.User{}, err
	}

	user, err := in.profile()
	if err != nil {
		return storage.User{}, err
	}
	user.Username = username
	return user, nil
}

// forUpdate проверяет тело запроса на обновление. Username необязателен:
// если он не передан, возвращается nil и имя пользователя не меняется.
func (in userInput) forUpdate() (*string, storage.User, error) {
	user, err := in.profile()
	if err != nil {
		return nil, storage.User{}, err
	}
	if in.Username == nil {
		return nil, user, nil
	}

	username, err := checkString("username", *in.Username, maxUsernameLen, notBlank)
	if err != nil {
		return nil, storage.User{}, err
	}
	user.Username = username
	return in.Username, user, nil
}

// profile проверяет необязательные поля пользователя. Отсутствующее поле
// превращается в пустую строку.
func (in userInput) profile() (storage.User, error) {
	var user storage.User
	var err error

	if user.FirstName, err = optional("firstName", in.FirstName, maxNameLen, nil); err != nil {
		return storage.User{}, err
	}
	if user.LastName, err = optional("lastName", in.LastName, maxNameLen, nil); err != nil {
		return storage.User{}, err
	}
	if user.Email, err = optional("email", in.Email, maxEmailLen, checkEmail); err != nil {
		return storage.User{}, err
	}
	if user.Phone, err = optional("phone", in.Phone, maxPhoneLen, checkPhone); err != nil {
		return storage.User{}, err
	}
	return user, nil
}

// decodeUser читает и разбирает тело запроса. Неизвестные поля считаются
// ошибкой, чтобы опечатка в имени поля не терялась молча.
func decodeUser(w http.ResponseWriter, r *http.Request) (userInput, error) {
	var in userInput

	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return userInput{}, classifyDecodeError(err)
	}
	// После объекта в теле не должно остаться ничего, кроме пробелов.
	if err := decoder.Decode(new(any)); err != io.EOF {
		return userInput{}, errTrailingJSON
	}
	return in, nil
}

func classifyDecodeError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return errBodyTooLarge
	}

	// Стандартная ошибка json о неизвестном поле: json: unknown field "name".
	var field string
	if _, parseErr := fmt.Sscanf(err.Error(), `json: unknown field %q`, &field); parseErr == nil {
		return fmt.Errorf("unknown field %q", field)
	}
	return errNotJSON
}

// optional возвращает значение необязательного строкового поля или пустую
// строку, если поле не передано.
func optional(name string, value *string, maxRunes int, rule func(string) error) (string, error) {
	if value == nil {
		return "", nil
	}
	return checkString(name, *value, maxRunes, rule)
}

// checkString проверяет длину строки и, если правило rule задано, её формат.
// Пустая строка допустима для любого правила.
func checkString(name, value string, maxRunes int, rule func(string) error) (string, error) {
	if utf8.RuneCountInString(value) > maxRunes {
		return "", fmt.Errorf("field %q must be at most %d characters", name, maxRunes)
	}
	if rule == nil {
		return value, nil
	}
	if err := rule(value); err != nil {
		return "", fmt.Errorf("field %q %v", name, err)
	}
	return value, nil
}

func notBlank(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("must not be empty")
	}
	return nil
}

func checkEmail(value string) error {
	if value == "" {
		return nil
	}
	// ParseAddress принимает адрес и без домена, поэтому домен проверяется отдельно.
	address, err := mail.ParseAddress(value)
	domain := value[strings.LastIndex(value, "@")+1:]
	if err != nil || address.Address != value || !strings.Contains(domain, ".") {
		return errors.New("must be an email address")
	}
	return nil
}

func checkPhone(value string) error {
	if value == "" {
		return nil
	}
	if !phonePattern.MatchString(value) {
		return errors.New("must be a phone number")
	}
	return nil
}
