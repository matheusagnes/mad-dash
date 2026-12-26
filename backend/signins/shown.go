package signins

import (
	"app/api"
	"app/models"
)

// Session is what the API shows of one.
type Session struct {
	ID         int64         `json:"id"`
	Method     models.Method `json:"method"`
	Device     *string       `json:"device"`
	IPAddress  *string       `json:"ipAddress"`
	CreatedAt  *string       `json:"createdAt"`
	LastUsedAt *string       `json:"lastUsedAt"`
	Current    bool          `json:"current"`
}

// Sessions describes them to who is in the current one, or in none of them.
func Sessions(open []models.AccessToken, current int64) []Session {
	shown := make([]Session, len(open))
	for i, session := range open {
		used := session.Used()
		shown[i] = Session{
			session.ID, session.Method, session.Device, session.IPAddress,
			api.Time(&session.CreatedAt), api.Time(&used), session.ID == current,
		}
	}

	return shown
}

// Attempt is what the API shows of a sign-in.
type Attempt struct {
	ID        int64          `json:"id"`
	Method    models.Method  `json:"method"`
	Outcome   models.Outcome `json:"outcome"`
	Device    *string        `json:"device"`
	IPAddress *string        `json:"ipAddress"`
	CreatedAt *string        `json:"createdAt"`
	User      *Person        `json:"user,omitzero"`
	By        *Person        `json:"by,omitzero"`
}

type Person struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Shown says who each attempt was of, and who else did it, when they were loaded.
func Shown(attempts []models.SignIn) []Attempt {
	shown := make([]Attempt, len(attempts))
	for i, one := range attempts {
		shown[i] = Attempt{ID: one.ID, Method: one.Method, Outcome: one.Outcome, Device: one.Device, IPAddress: one.IPAddress, CreatedAt: api.Time(&one.CreatedAt)}
		if one.User != nil {
			shown[i].User = &Person{one.User.ULID, one.User.Name, one.User.Email}
		}
		if one.By != nil {
			shown[i].By = &Person{one.By.ULID, one.By.Name, one.By.Email}
		}
	}

	return shown
}
