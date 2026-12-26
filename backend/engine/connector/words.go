package connector

// words are the titles of the columns and of the tables, in English, Portuguese and Spanish.
// The same name means the same thing in every connector, so that numbers of two networks can
// be put side by side. A test fails when a declared column has none.
var words = map[string][3]string{
	"account_id":   {"Account ID", "ID da conta", "ID de la cuenta"},
	"account_name": {"Account", "Conta", "Cuenta"},
	"date":         {"Date", "Data", "Fecha"},
	"read_at":      {"Read at", "Lido em", "Leído el"},
	"is_complete":  {"Complete data", "Dado completo", "Dato completo"},

	"campaign_id":        {"Campaign ID", "ID da campanha", "ID de la campaña"},
	"campaign":           {"Campaign", "Campanha", "Campaña"},
	"ad_group_id":        {"Ad set or group ID", "ID do conjunto ou grupo de anúncios", "ID del conjunto o grupo de anuncios"},
	"ad_group":           {"Ad set or group", "Conjunto ou grupo de anúncios", "Conjunto o grupo de anuncios"},
	"ad_id":              {"Ad ID", "ID do anúncio", "ID del anuncio"},
	"ad":                 {"Ad", "Anúncio", "Anuncio"},
	"objective":          {"Objective", "Objetivo", "Objetivo"},
	"status":             {"Status", "Situação", "Estado"},
	"platform":           {"Platform", "Plataforma", "Plataforma"},
	"age":                {"Age", "Faixa de idade", "Rango de edad"},
	"gender":             {"Gender", "Gênero", "Género"},
	"spend":              {"Spend", "Investimento", "Inversión"},
	"impressions":        {"Impressions", "Impressões", "Impresiones"},
	"reach":              {"Reach", "Alcance", "Alcance"},
	"frequency":          {"Frequency", "Frequência", "Frecuencia"},
	"clicks":             {"Clicks", "Cliques", "Clics"},
	"link_clicks":        {"Link clicks", "Cliques no link", "Clics en el enlace"},
	"landing_page_views": {"Landing page views", "Visualizações da página de destino", "Vistas de la página de destino"},
	"leads":              {"Leads", "Leads", "Leads"},
	"purchases":          {"Purchases", "Compras", "Compras"},
	"purchase_value":     {"Purchase value", "Valor das compras", "Valor de las compras"},
	"new_followers":      {"New followers", "Novos seguidores", "Nuevos seguidores"},
	"followers":          {"Followers", "Seguidores", "Seguidores"},
	"following":          {"Following", "Seguindo", "Siguiendo"},
	"page_likes":         {"Page likes", "Curtidas da página", "Me gusta de la página"},
	"views":              {"Views", "Visualizações", "Visualizaciones"},
	"engagement":         {"Interactions", "Interações", "Interacciones"},
	"accounts_engaged":   {"Accounts engaged", "Contas com interação", "Cuentas que interactuaron"},
	"video_views":        {"Video views", "Visualizações de vídeo", "Reproducciones de video"},
	"reactions":          {"Reactions", "Reações", "Reacciones"},
	"profile_views":      {"Profile visits", "Visitas ao perfil", "Visitas al perfil"},
	"likes":              {"Likes", "Curtidas", "Me gusta"},
	"comments":           {"Comments", "Comentários", "Comentarios"},
	"saves":              {"Saves", "Salvamentos", "Guardados"},
	"shares":             {"Shares", "Compartilhamentos", "Compartidos"},
	"replies":            {"Replies", "Respostas", "Respuestas"},
	"taps":               {"Taps to move on or back", "Toques para avançar ou voltar", "Toques para avanzar o volver"},
	"watch_ms":           {"Average watch time (ms)", "Tempo médio assistido (ms)", "Tiempo medio de reproducción (ms)"},
	"post_id":            {"Post ID", "ID da publicação", "ID de la publicación"},
	"post":               {"Post", "Publicação", "Publicación"},
	"posts":              {"Posts", "Publicações", "Publicaciones"},
	"published_at":       {"Published at", "Publicado em", "Publicado el"},
	"link":               {"Link", "Link", "Enlace"},
	"format":             {"Format", "Formato", "Formato"},

	"performance": {"Performance by ad", "Desempenho por anúncio", "Rendimiento por anuncio"},
	"totals":      {"Totals by day", "Totais por dia", "Totales por día"},
	"placements":  {"By platform", "Por plataforma", "Por plataforma"},
	"audience":    {"By age and gender", "Por idade e gênero", "Por edad y género"},
	"campaigns":   {"Campaigns", "Campanhas", "Campañas"},
	"days":        {"By day", "Por dia", "Por día"},
	"stories":     {"Stories", "Stories", "Historias"},

	"channel":          {"Channel", "Canal", "Canal"},
	"keyword_id":       {"Keyword ID", "ID da palavra-chave", "ID de la palabra clave"},
	"keyword":          {"Keyword", "Palavra-chave", "Palabra clave"},
	"match_type":       {"Match type", "Tipo de correspondência", "Tipo de concordancia"},
	"conversions":      {"Conversions", "Conversões", "Conversiones"},
	"conversion_value": {"Conversion value", "Valor das conversões", "Valor de las conversiones"},
	"sessions":         {"Sessions", "Sessões", "Sesiones"},
	"users":            {"Users", "Usuários", "Usuarios"},
	"new_users":        {"New users", "Novos usuários", "Usuarios nuevos"},
	"active_users":     {"Active users", "Usuários ativos", "Usuarios activos"},
	"engaged_sessions": {"Engaged sessions", "Sessões engajadas", "Sesiones con interacción"},
	"session_seconds":  {"Average session (seconds)", "Duração média da sessão (segundos)", "Duración media de la sesión (segundos)"},
	"engaged_seconds":  {"Time on the page (seconds)", "Tempo na página (segundos)", "Tiempo en la página (segundos)"},
	"page_views":       {"Page views", "Visualizações de página", "Vistas de página"},
	"revenue":          {"Revenue", "Receita", "Ingresos"},
	"source":           {"Source", "Origem", "Fuente"},
	"medium":           {"Medium", "Mídia", "Medio"},
	"page":             {"Page", "Página", "Página"},
	"device":           {"Device", "Dispositivo", "Dispositivo"},
	"country":          {"Country", "País", "País"},
	"region":           {"Region", "Região", "Región"},
	"city":             {"City", "Cidade", "Ciudad"},
	"event":            {"Event", "Evento", "Evento"},
	"event_count":      {"Times", "Vezes", "Veces"},
	"query":            {"Search", "Pesquisa", "Búsqueda"},
	"click_rate":       {"Click rate", "Taxa de cliques", "Tasa de clics"},
	"position":         {"Average position", "Posição média", "Posición media"},

	"by_campaign": {"By campaign", "Por campanha", "Por campaña"},
	"by_ad_group": {"By ad group", "Por grupo de anúncios", "Por grupo de anuncios"},
	"by_keyword":  {"By keyword", "Por palavra-chave", "Por palabra clave"},
	"channels":    {"Channels", "Canais", "Canales"},
	"pages":       {"Pages", "Páginas", "Páginas"},
	"devices":     {"Devices", "Dispositivos", "Dispositivos"},
	"places":      {"Places", "Lugares", "Lugares"},
	"events":      {"Events", "Eventos", "Eventos"},
	"queries":     {"Searches", "Pesquisas", "Búsquedas"},
}

var languages = map[string]int{"en": 0, "pt": 1, "es": 2}

// Title is the name of a column or of a table for people, or empty.
func Title(name, language string) string {
	found, ok := words[name]
	if !ok {
		return ""
	}

	return found[languages[language[:min(2, len(language))]]]
}
