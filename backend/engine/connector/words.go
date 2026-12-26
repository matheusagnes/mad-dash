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

	"orders":            {"Orders", "Pedidos", "Pedidos"},
	"order_items":       {"Order items", "Itens dos pedidos", "Artículos de los pedidos"},
	"products":          {"Products", "Produtos", "Productos"},
	"customers":         {"Customers", "Clientes", "Clientes"},
	"invoices":          {"Invoices", "Notas fiscais", "Facturas"},
	"sales":             {"Sales", "Vendas", "Ventas"},
	"subscriptions":     {"Subscriptions", "Assinaturas", "Suscripciones"},
	"order_id":          {"Order ID", "ID do pedido", "ID del pedido"},
	"order_number":      {"Order number", "Número do pedido", "Número del pedido"},
	"item_id":           {"Item ID", "ID do item", "ID del artículo"},
	"created_at":        {"Created at", "Criado em", "Creado el"},
	"updated_at":        {"Updated at", "Atualizado em", "Actualizado el"},
	"paid_at":           {"Paid at", "Pago em", "Pagado el"},
	"cancelled_at":      {"Cancelled at", "Cancelado em", "Cancelado el"},
	"refunded_at":       {"Refunded at", "Reembolsado em", "Reembolsado el"},
	"payment_status":    {"Payment status", "Situação do pagamento", "Estado del pago"},
	"shipping_status":   {"Shipping status", "Situação do envio", "Estado del envío"},
	"is_paid":           {"Paid", "Pago", "Pagado"},
	"currency":          {"Currency", "Moeda", "Moneda"},
	"total":             {"Total", "Total", "Total"},
	"subtotal":          {"Products total", "Total dos produtos", "Total de los productos"},
	"discount":          {"Discount", "Desconto", "Descuento"},
	"shipping":          {"Shipping", "Frete", "Envío"},
	"tax":               {"Taxes", "Impostos", "Impuestos"},
	"refunded":          {"Refunded", "Reembolsado", "Reembolsado"},
	"fee":               {"Fee of the platform", "Taxa da plataforma", "Comisión de la plataforma"},
	"net":               {"Net amount", "Valor líquido", "Importe neto"},
	"net_currency":      {"Currency of the net amount", "Moeda do valor líquido", "Moneda del importe neto"},
	"payment_method":    {"Payment method", "Forma de pagamento", "Forma de pago"},
	"payment_type":      {"Payment type", "Tipo de cobrança", "Tipo de cobro"},
	"installments":      {"Installments", "Parcelas", "Cuotas"},
	"sales_channel":     {"Sales channel", "Canal de venda", "Canal de venta"},
	"seller":            {"Seller", "Vendedor", "Vendedor"},
	"customer_id":       {"Customer ID", "ID do cliente", "ID del cliente"},
	"customer_name":     {"Customer name", "Nome do cliente", "Nombre del cliente"},
	"customer_email":    {"Customer email", "E-mail do cliente", "Correo del cliente"},
	"customer_phone":    {"Customer phone", "Telefone do cliente", "Teléfono del cliente"},
	"customer_document": {"Customer document", "Documento do cliente", "Documento del cliente"},
	"product_id":        {"Product ID", "ID do produto", "ID del producto"},
	"variant_id":        {"Variation ID", "ID da variação", "ID de la variante"},
	"product":           {"Product", "Produto", "Producto"},
	"sku":               {"SKU", "SKU", "SKU"},
	"category":          {"Category", "Categoria", "Categoría"},
	"brand":             {"Brand", "Marca", "Marca"},
	"quantity":          {"Quantity", "Quantidade", "Cantidad"},
	"price":             {"Price", "Preço", "Precio"},
	"sale_price":        {"Sale price", "Preço promocional", "Precio promocional"},
	"cost":              {"Cost", "Custo", "Costo"},
	"stock":             {"Stock", "Estoque", "Existencias"},
	"orders_count":      {"Orders", "Pedidos", "Pedidos"},
	"total_spent":       {"Total spent", "Total gasto", "Total gastado"},
	"has_bought":        {"Has bought", "Já comprou", "Ya compró"},
	"invoice_id":        {"Invoice ID", "ID da nota", "ID de la factura"},
	"invoice_number":    {"Invoice number", "Número da nota", "Número de la factura"},
	"invoice_type":      {"Invoice type", "Tipo da nota", "Tipo de factura"},
	"offer":             {"Offer", "Oferta", "Oferta"},
	"role":              {"Your part in the sale", "Seu papel na venda", "Su papel en la venta"},
	"source_code":       {"Source code", "Código de origem", "Código de origen"},
	"subscription_id":   {"Subscription ID", "ID da assinatura", "ID de la suscripción"},
	"is_subscription":   {"Subscription", "Assinatura", "Suscripción"},
	"charge_number":     {"Charge number", "Número da cobrança", "Número del cobro"},
	"charge_days":       {"Days between charges", "Dias entre cobranças", "Días entre cobros"},
	"started_at":        {"Started at", "Começou em", "Comenzó el"},
	"ended_at":          {"Ended at", "Terminou em", "Terminó el"},
	"next_charge_at":    {"Next charge", "Próxima cobrança", "Próximo cobro"},
	"is_trial":          {"In trial", "Em teste", "En prueba"},
	"plan":              {"Plan", "Plano", "Plan"},
}

// notes say why the numbers of a column cannot be added up, and what to do in its place, in the same
// languages. A day of reach added to the next counts the same people twice.
var notes = map[string][3]string{
	"reach":            people,
	"accounts_engaged": people,
	"users":            people,
	"active_users":     people,
	"session_seconds": {
		"Already an average. For a period, weigh each day by its sessions, and do not add up the days.",
		"Já é uma média. Para um período, pondere cada dia pelas sessões e não some os dias.",
		"Ya es un promedio. Para un período, pondere cada día por sus sesiones y no sume los días.",
	},
	"click_rate": {
		"Clicks divided by impressions. For a period, divide the sum of the clicks by the sum of the impressions.",
		"Cliques divididos pelas impressões. Para um período, divida a soma dos cliques pela soma das impressões.",
		"Clics divididos por las impresiones. Para un período, divida la suma de los clics por la suma de las impresiones.",
	},
	"position": {
		"Already an average. For a period, weigh each row by its impressions, and do not add up the rows.",
		"Já é uma média. Para um período, pondere cada linha pelas impressões e não some as linhas.",
		"Ya es un promedio. Para un período, pondere cada fila por sus impresiones y no sume las filas.",
	},
	"followers":  photo,
	"following":  photo,
	"page_likes": photo,
	"posts":      photo,
	"frequency": {
		"Impressions divided by reach. It cannot be added up nor averaged.",
		"Impressões divididas pelo alcance. Não pode ser somada nem entrar em média.",
		"Impresiones divididas por el alcance. No se puede sumar ni promediar.",
	},
	"watch_ms": {
		"Already an average of each post. Weigh it by the views, and do not add it up.",
		"Já é a média de cada publicação. Pondere pelas visualizações e não some.",
		"Ya es el promedio de cada publicación. Pondérelo por las visualizaciones y no lo sume.",
	},
}

var (
	people = [3]string{
		"Each person counts once, so the numbers of two days or of two rows cannot be added up nor averaged.",
		"Cada pessoa conta uma vez, então os números de dois dias ou de duas linhas não podem ser somados nem entrar em média.",
		"Cada persona cuenta una vez, así que los números de dos días o de dos filas no se pueden sumar ni promediar.",
	}
	photo = [3]string{
		"How it was on that day. For a period, take its last day, and do not add up the days.",
		"Como estava naquele dia. Para um período, use o último dia e não some os dias.",
		"Cómo estaba ese día. Para un período, use el último día y no sume los días.",
	}
)

// Adds tells whether the numbers of two rows put together are the number of both.
func (c Column) Adds() bool { return notes[c.Name] == [3]string{} }

// Note is what somebody has to know of a column before they use it, or empty.
func Note(name, language string) string {
	return notes[name][languages[language[:min(2, len(language))]]]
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
