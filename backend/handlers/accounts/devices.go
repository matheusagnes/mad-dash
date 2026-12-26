package accounts

import (
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/devices"
	"app/input"
	"app/models"
	"app/notify"
	"app/tokens"
)

type shownDevice struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	CreatedAt  *string `json:"createdAt"`
	LastSentAt *string `json:"lastSentAt"`
	// Failed: the last notice did not get there.
	Failed bool `json:"failed"`
}

func showDevice(device *models.PushDevice) shownDevice {
	return shownDevice{device.ID, device.Name, api.Time(&device.CreatedAt), api.Time(device.LastSentAt), device.LastError != nil}
}

func IndexDevices(r *web.Request) *web.Response {
	user := r.User[models.User]()
	from, err := devices.Pusher(r)
	if err != nil {
		return web.Fail(err)
	}
	key, err := from.PublicKey()
	if err != nil {
		return web.Fail(err)
	}
	found, err := devices.Of(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	list := make([]shownDevice, len(found))
	for i := range found {
		list[i] = showDevice(&found[i])
	}

	return api.OK(struct {
		// Key is what the browser asks for before it lets this installation show notices.
		Key     string        `json:"key"`
		Devices []shownDevice `json:"devices"`
	}{key, list})
}

// browser reads what the browser gave.
func browser(r *web.Request) (notify.Device, error) {
	if user := r.User[models.User](); user.DemoExpiresAt != nil || user.SessionID == 0 {
		return notify.Device{}, api.Fail(http.StatusForbidden, api.AuthForbidden, "This session has no notices.")
	}
	data, err := input.Read(r)
	if err != nil {
		return notify.Device{}, err
	}
	data, err = data.Validate(r,
		input.F("endpoint", "required|string|max:2048"), input.F("p256dh", "required|string|max:128"), input.F("auth", "required|string|max:64"))

	return notify.Device{Endpoint: data.String("endpoint"), Key: data.String("p256dh"), Auth: data.String("auth")}, err
}

func deviceFailure(err error) error {
	switch {
	case errors.Is(err, notify.ErrNotADevice):
		return api.Fail(http.StatusUnprocessableEntity, api.AccountDeviceUnknown, "This browser has no way to receive notices.")
	case errors.Is(err, devices.ErrMost):
		return api.Fail(http.StatusConflict, api.AccountDevicesFull, "Remove a device before adding another.")
	}

	return err
}

func StoreDevice(r *web.Request) *web.Response {
	address, err := browser(r)
	if err != nil {
		return web.Fail(err)
	}
	device, err := devices.Add(r, r.User[models.User](), tokens.Device(r), address)
	if err != nil {
		return web.Fail(deviceFailure(err))
	}

	return api.Created(showDevice(device))
}

// RenewDevice answers 404 for a device that was removed, or that is of whoever was here before.
func RenewDevice(r *web.Request) *web.Response {
	device, err := ownDevice(r)
	if err != nil {
		return web.Fail(err)
	}
	address, err := browser(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := devices.Renew(r, r.User[models.User](), device, tokens.Device(r), address); err != nil {
		return web.Fail(deviceFailure(err))
	}

	return api.OK(showDevice(device))
}

func ownDevice(r *web.Request) (*models.PushDevice, error) {
	id, err := r.PathInt("id")
	if err != nil {
		return nil, api.NotFound()
	}
	mine, err := devices.Of(r, r.User[models.User]().ID)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(mine, func(device models.PushDevice) bool { return device.ID == id })
	if at < 0 {
		return nil, api.NotFound()
	}

	return &mine[at], nil
}

// TestDevice shows a notice for the person to see that they arrive.
func TestDevice(r *web.Request) *web.Response {
	device, err := ownDevice(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := devices.Send(r, device, notify.NoticeOf(r, notify.Message{Kind: notify.Check, URL: "/settings/account"}), true); err != nil {
		return web.Fail(api.Fail(http.StatusBadGateway, api.AccountDeviceSilent, "The notice did not get to the device."))
	}

	return web.NoContent()
}

func DestroyDevice(r *web.Request) *web.Response {
	device, err := ownDevice(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, device); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
