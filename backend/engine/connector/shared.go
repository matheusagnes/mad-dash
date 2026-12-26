package connector

// What package social has in common with the connectors of the same companies. The apps are not in
// common: the one that publishes is registered apart, so the one that reads never has a permission to
// write.

// MetaLogin is the login of Facebook and Instagram through another app.
func MetaLogin(app string, scopes ...string) *OAuth { return through(app, meta(scopes...)) }

func GoogleLogin(app string, scopes ...string) *OAuth { return through(app, google(scopes...)) }

func LinkedinLogin(app string, scopes ...string) *OAuth { return through(app, atLinkedin(scopes...)) }

func PinterestLogin(app string, scopes ...string) *OAuth { return through(app, atPinterest(scopes...)) }

func ThreadsLogin(app string, scopes ...string) *OAuth {
	login := *threads{}.Spec().Auth.OAuth
	login.Scopes = scopes

	return through(app, &login)
}

func TiktokLogin(app string, scopes ...string) *OAuth {
	login := *tiktok.Spec().Auth.OAuth
	login.Scopes = scopes

	return through(app, &login)
}

func through(app string, login *OAuth) *OAuth {
	login.App, login.WritesToo = app, true

	return login
}

var (
	MetaCall       = metaCall
	MetaIdentity   = metaIdentity
	GoogleIdentity = googleIdentity
	LinkedinCall   = linkedinCall
	LinkedinPages  = linkedinOrganizations
	PinterestUser  = pinterestUser
	ThreadsCall    = threadsCall
	TiktokUser     = tiktokUser
	JudgeTiktok    = judgeTikTok
	Fail           = fail
	Reason         = reason
	Decode         = decode
	JudgeStatus    = judge
)
