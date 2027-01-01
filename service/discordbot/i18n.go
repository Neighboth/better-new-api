package discordbot

import (
	"fmt"
	"strings"
)

// siteLanguage is one of the eight languages the site dashboard supports.
type siteLanguage struct {
	Code  string
	Label string
}

// SiteLanguages lists the exact set of site languages offered by the bot
// language picker and by the settings page.
var SiteLanguages = []siteLanguage{
	{"en", "English"},
	{"tr", "Türkçe"},
	{"zh", "简体中文"},
	{"zh-TW", "繁體中文"},
	{"fr", "Français"},
	{"ru", "Русский"},
	{"ja", "日本語"},
	{"vi", "Tiếng Việt"},
}

// NormalizeBotLanguage maps the many spellings used in options and Discord
// interactions onto one of the eight site language codes.
func NormalizeBotLanguage(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	switch normalized {
	case "zh", "zh-cn", "zh-hans", "zh-sg", "cn", "zh_cn":
		return "zh"
	case "zh-tw", "zh-hk", "zh-hant", "zh_tw":
		return "zh-TW"
	case "tr", "tr-tr":
		return "tr"
	case "fr", "fr-fr":
		return "fr"
	case "ru", "ru-ru":
		return "ru"
	case "ja", "ja-jp":
		return "ja"
	case "vi", "vi-vn":
		return "vi"
	case "en", "en-us", "en-gb":
		return "en"
	}
	return "en"
}

// botCatalog holds every user-facing bot string for the eight site languages.
// Values use {1}, {2} placeholders filled by botText.
var botCatalog = map[string]map[string]string{
	"error.relay_status": {
		"en":    "The gateway rejected this request (HTTP %d). No media was generated. Ask the administrator to check the selected channel's error log.",
		"tr":    "Ağ geçidi bu isteği reddetti (HTTP %d). Medya oluşturulmadı. Yöneticiden seçilen kanalın hata günlüğünü kontrol etmesini isteyin.",
		"zh":    "网关拒绝了此请求（HTTP %d），未生成媒体。请管理员检查所选渠道的错误日志。",
		"zh-TW": "閘道拒絕此請求（HTTP %d），未產生媒體。請管理員檢查所選管道的錯誤日誌。",
		"fr":    "La passerelle a refusé cette demande (HTTP %d). Aucun média généré. Demandez à l’administrateur de vérifier le journal du canal choisi.",
		"ru":    "Шлюз отклонил запрос (HTTP %d). Медиа не создано. Попросите администратора проверить журнал выбранного канала.",
		"ja":    "ゲートウェイがリクエストを拒否しました（HTTP %d）。メディアは生成されていません。管理者に選択チャネルのエラーログ確認を依頼してください。",
		"vi":    "Cổng từ chối yêu cầu (HTTP %d). Chưa tạo nội dung. Hãy nhờ quản trị viên kiểm tra nhật ký lỗi của kênh đã chọn.",
	},
	"error.provider_auth": {
		"en":    "The provider rejected its configured credential. Ask the administrator to check the channel API key and account permissions.",
		"tr":    "Sağlayıcı, kanalda kayıtlı kimlik bilgisini reddetti. Yöneticiden kanalın API anahtarını ve hesap yetkilerini kontrol etmesini isteyin.",
		"zh":    "提供商拒绝了配置的凭据。请管理员检查渠道 API 密钥和账户权限。",
		"zh-TW": "供應商拒絕了設定的憑證。請管理員檢查管道 API 金鑰及帳號權限。",
		"fr":    "Le fournisseur a refusé les identifiants configurés. Demandez à l’administrateur de vérifier la clé API et les droits du compte.",
		"ru":    "Провайдер отклонил настроенные учётные данные. Попросите администратора проверить API-ключ канала и права аккаунта.",
		"ja":    "プロバイダーが設定済みの認証情報を拒否しました。管理者に API キーとアカウント権限の確認を依頼してください。",
		"vi":    "Nhà cung cấp từ chối thông tin xác thực đã cấu hình. Hãy nhờ quản trị viên kiểm tra khóa API và quyền tài khoản.",
	},
	"error.video_pending": {
		"en":    "Video processing has not finished. Check its task in Studio before submitting another request.",
		"tr":    "Video işleme henüz tamamlanmadı. Yeniden istek göndermeden önce Studio'daki görevini kontrol edin.",
		"zh":    "视频处理尚未完成。再次提交前，请先在 Studio 中查看任务。",
		"zh-TW": "影片處理尚未完成。再次提交前，請先在 Studio 查看任務。",
		"fr":    "Le traitement vidéo n’est pas terminé. Consultez la tâche dans Studio avant de renvoyer une demande.",
		"ru":    "Обработка видео ещё не завершена. Проверьте задачу в Studio перед повторной отправкой.",
		"ja":    "動画処理はまだ完了していません。再送信する前に Studio でタスクを確認してください。",
		"vi":    "Video chưa xử lý xong. Kiểm tra tác vụ trong Studio trước khi gửi yêu cầu khác.",
	},
	"error.video_failed": {
		"en":    "The provider marked the video task as failed. Check the task error in Studio; no playable video was returned.",
		"tr":    "Sağlayıcı video görevini başarısız olarak işaretledi. Studio'daki görev hatasını kontrol edin; oynatılabilir video dönmedi.",
		"zh":    "提供商将视频任务标记为失败。请在 Studio 查看任务错误；未返回可播放视频。",
		"zh-TW": "供應商將影片任務標記為失敗。請在 Studio 查看任務錯誤；未回傳可播放影片。",
		"fr":    "Le fournisseur a signalé l’échec de la tâche vidéo. Consultez l’erreur dans Studio ; aucune vidéo lisible reçue.",
		"ru":    "Провайдер отметил задачу видео как неудачную. Проверьте ошибку в Studio; воспроизводимое видео не получено.",
		"ja":    "プロバイダーが動画タスクを失敗としました。Studio でエラーを確認してください。再生可能な動画は返されませんでした。",
		"vi":    "Nhà cung cấp báo tác vụ video thất bại. Kiểm tra lỗi trong Studio; chưa nhận được video có thể phát.",
	},
	"generation.busy": {
		"en": "Your request is already being processed. This message and warning will be removed shortly.",
		"tr": "İsteğin zaten işleniyor. Bu mesaj ve uyarı birazdan silinecek.",
		"zh": "你的请求正在处理中。此消息和提示即将删除。", "zh-TW": "你的請求正在處理中。此訊息和提示即將刪除。",
		"fr": "Votre demande est déjà en cours de traitement. Ce message et cet avertissement seront bientôt supprimés.",
		"ru": "Ваш запрос уже обрабатывается. Это сообщение и уведомление скоро будут удалены.",
		"ja": "リクエストは処理中です。このメッセージと通知はまもなく削除されます。", "vi": "Yêu cầu của bạn đang được xử lý. Tin nhắn này và thông báo sẽ sớm được xóa.",
	},
	"footer.turn": {
		"en": "Turn {1}", "tr": "Tur {1}", "zh": "第 {1} 轮", "zh-TW": "第 {1} 輪",
		"fr": "Tour {1}", "ru": "Ход {1}", "ja": "ターン {1}", "vi": "Lượt {1}",
	},
	"btn.reset_memory": {
		"en": "Reset Memory", "tr": "Hafızayı Sıfırla", "zh": "重置记忆", "zh-TW": "重設記憶",
		"fr": "Réinitialiser la mémoire", "ru": "Сбросить память", "ja": "記憶をリセット", "vi": "Xóa bộ nhớ",
	},
	"chat.greeting": {
		"en": "Hello 🙂 How can I help you?", "tr": "Merhaba 🙂 Sana nasıl yardımcı olabilirim?",
		"fr": "Bonjour 🙂 Comment puis-je vous aider ?", "ru": "Здравствуйте 🙂 Чем я могу вам помочь?",
		"zh": "您好 🙂 有什么可以帮您？", "zh-TW": "您好 🙂 有什麼可以幫您？",
		"ja": "こんにちは 🙂 どのようにお手伝いできますか？", "vi": "Xin chào 🙂 Tôi có thể giúp gì cho bạn?",
	},
	"btn.change_language": {
		"en": "Change Language", "tr": "Dili Değiştir", "zh": "更改语言", "zh-TW": "變更語言",
		"fr": "Changer la langue", "ru": "Изменить язык", "ja": "言語を変更", "vi": "Đổi ngôn ngữ",
	},
	"btn.delete": {
		"en": "Delete", "tr": "Sil", "zh": "删除", "zh-TW": "刪除",
		"fr": "Supprimer", "ru": "Удалить", "ja": "削除", "vi": "Xóa",
	},
	"btn.send_dm": {
		"en": "Send to DM", "tr": "DM'e Gönder", "zh": "发送到私信", "zh-TW": "傳送到私訊",
		"fr": "Envoyer en MP", "ru": "Отправить в ЛС", "ja": "DMに送信", "vi": "Gửi tin nhắn riêng",
	},
	"btn.open_video": {
		"en": "Open the video", "tr": "Videoyu aç", "zh": "打开视频", "zh-TW": "開啟影片",
		"fr": "Ouvrir la vidéo", "ru": "Открыть видео", "ja": "動画を開く", "vi": "Mở video",
	},
	"btn.open_studio": {
		"en": "Open Studio", "tr": "Stüdyoyu aç", "zh": "打开工作室", "zh-TW": "開啟工作室",
		"fr": "Ouvrir le Studio", "ru": "Открыть Studio", "ja": "スタジオを開く", "vi": "Mở Studio",
	},
	"memory.reset_done": {
		"en":    "Conversation memory has been reset for this channel.",
		"tr":    "Bu kanaldaki sohbet hafızası sıfırlandı.",
		"zh":    "此频道的对话记忆已重置。",
		"zh-TW": "此頻道的對話記憶已重設。",
		"fr":    "La mémoire de conversation de ce salon a été réinitialisée.",
		"ru":    "Память переписки в этом канале сброшена.",
		"ja":    "このチャンネルの会話記憶をリセットしました。",
		"vi":    "Bộ nhớ trò chuyện của kênh này đã được xóa.",
	},
	"memory.reset_denied": {
		"en":    "Only the user who received this reply can reset their memory.",
		"tr":    "Hafızayı yalnızca bu yanıtı alan kullanıcı sıfırlayabilir.",
		"zh":    "只有收到此回复的用户才能重置自己的记忆。",
		"zh-TW": "只有收到此回覆的使用者才能重設自己的記憶。",
		"fr":    "Seul l’utilisateur ayant reçu cette réponse peut réinitialiser sa mémoire.",
		"ru":    "Сбросить память может только пользователь, получивший этот ответ.",
		"ja":    "この返信を受け取ったユーザーのみが記憶をリセットできます。",
		"vi":    "Chỉ người dùng nhận được phản hồi này mới có thể xóa bộ nhớ.",
	},
	"language.title": {
		"en":    "Choose a language for this embed",
		"tr":    "Bu mesaj için dil seçin",
		"zh":    "为此消息选择语言",
		"zh-TW": "為此訊息選擇語言",
		"fr":    "Choisissez une langue pour ce message",
		"ru":    "Выберите язык для этого сообщения",
		"ja":    "この埋め込みの言語を選択",
		"vi":    "Chọn ngôn ngữ cho tin nhắn này",
	},
	"language.placeholder": {
		"en":    "Select one of the 8 site languages",
		"tr":    "Sitedeki 8 dilden birini seçin",
		"zh":    "选择站点支持的 8 种语言之一",
		"zh-TW": "選擇網站支援的 8 種語言之一",
		"fr":    "Sélectionnez l’une des 8 langues du site",
		"ru":    "Выберите один из 8 языков сайта",
		"ja":    "サイトの8言語から選択してください",
		"vi":    "Chọn một trong 8 ngôn ngữ của trang",
	},
	"language.expired": {
		"en":    "This embed can no longer be translated. Please request a new one.",
		"tr":    "Bu mesaj artık çevrilemiyor. Lütfen yeni bir istek oluşturun.",
		"zh":    "此消息已无法翻译，请重新发起请求。",
		"zh-TW": "此訊息已無法翻譯，請重新發起請求。",
		"fr":    "Ce message ne peut plus être traduit. Veuillez en demander un nouveau.",
		"ru":    "Это сообщение больше нельзя перевести. Запросите новое.",
		"ja":    "この埋め込みは翻訳できなくなりました。新しくリクエストしてください。",
		"vi":    "Tin nhắn này không thể dịch được nữa. Vui lòng yêu cầu lại.",
	},
	"error.friendly": {
		"en":    "We can't help with your request right now, please try again later.",
		"tr":    "Şu anda isteğinize yardımcı olamıyoruz, lütfen daha sonra tekrar deneyin.",
		"zh":    "我们目前无法处理您的请求，请稍后再试。",
		"zh-TW": "我們目前無法處理您的請求，請稍後再試。",
		"fr":    "Nous ne pouvons pas répondre à votre demande pour le moment, veuillez réessayer plus tard.",
		"ru":    "Сейчас мы не можем выполнить ваш запрос, пожалуйста, попробуйте позже.",
		"ja":    "現在ご要望にお応えできません。しばらくしてからもう一度お試しください。",
		"vi":    "Hiện tại chúng tôi chưa thể đáp ứng yêu cầu của bạn, vui lòng thử lại sau.",
	},
	"link.required": {
		"en":    "Link your site account with `/link` to use AI features.",
		"tr":    "Yapay zekâ özelliklerini kullanmak için `/link` komutuyla site hesabını bağla.",
		"zh":    "请使用 `/link` 绑定站点账号后使用 AI 功能。",
		"zh-TW": "請使用 `/link` 綁定網站帳號後使用 AI 功能。",
		"fr":    "Liez votre compte du site avec `/link` pour utiliser les fonctionnalités IA.",
		"ru":    "Привяжите аккаунт сайта командой `/link`, чтобы использовать ИИ-функции.",
		"ja":    "AI機能を使うには `/link` でサイトアカウントを連携してください。",
		"vi":    "Hãy liên kết tài khoản trang web bằng `/link` để sử dụng tính năng AI.",
	},
	"link.title": {
		"en":    "## Discord Account Linking",
		"tr":    "## Discord Hesap Bağlama",
		"zh":    "## Discord 账号绑定",
		"zh-TW": "## Discord 帳號綁定",
		"fr":    "## Liaison du compte Discord",
		"ru":    "## Привязка аккаунта Discord",
		"ja":    "## Discord アカウント連携",
		"vi":    "## Liên kết tài khoản Discord",
	},
	"link.description": {
		"en":    "Sign in to the site within 5 minutes and enter the code below in the Discord linking field of your profile. Do not share the code or the link.",
		"tr":    "5 dakika içinde siteye giriş yap ve aşağıdaki kodu profilindeki Discord bağlama alanına gir. Kodu ve bağlantıyı paylaşma.",
		"zh":    "请在 5 分钟内登录站点，并将下方代码填入个人资料中的 Discord 绑定栏。请勿分享代码或链接。",
		"zh-TW": "請在 5 分鐘內登入網站，並將下方代碼填入個人資料中的 Discord 綁定欄。請勿分享代碼或連結。",
		"fr":    "Connectez-vous au site dans les 5 minutes et saisissez le code ci-dessous dans le champ de liaison Discord de votre profil. Ne partagez ni le code ni le lien.",
		"ru":    "Войдите на сайт в течение 5 минут и введите код ниже в поле привязки Discord в профиле. Не делитесь кодом и ссылкой.",
		"ja":    "5分以内にサイトへログインし、下のコードをプロフィールのDiscord連携欄に入力してください。コードとリンクは共有しないでください。",
		"vi":    "Đăng nhập vào trang web trong vòng 5 phút và nhập mã bên dưới vào mục liên kết Discord trong hồ sơ của bạn. Không chia sẻ mã hoặc liên kết.",
	},
	"link.code_label": {
		"en": "**One-time code:**", "tr": "**Tek kullanımlık kod:**", "zh": "**一次性代码：**", "zh-TW": "**一次性代碼：**",
		"fr": "**Code à usage unique :**", "ru": "**Одноразовый код:**", "ja": "**ワンタイムコード：**", "vi": "**Mã dùng một lần:**",
	},
	"link.open_profile": {
		"en": "Open site profile", "tr": "Site profilini aç", "zh": "打开站点个人资料", "zh-TW": "開啟網站個人資料",
		"fr": "Ouvrir le profil du site", "ru": "Открыть профиль сайта", "ja": "サイトのプロフィールを開く", "vi": "Mở hồ sơ trang web",
	},
	"link.unavailable": {
		"en":    "Could not create the link. Please try again later.",
		"tr":    "Bağlantı oluşturulamadı. Lütfen daha sonra tekrar deneyin.",
		"zh":    "无法创建绑定链接，请稍后再试。",
		"zh-TW": "無法建立綁定連結，請稍後再試。",
		"fr":    "Impossible de créer le lien. Veuillez réessayer plus tard.",
		"ru":    "Не удалось создать ссылку. Попробуйте позже.",
		"ja":    "リンクを作成できませんでした。後でもう一度お試しください。",
		"vi":    "Không thể tạo liên kết. Vui lòng thử lại sau.",
	},
	"role.denied": {
		"en":    "You don't have the required role to use this feature.",
		"tr":    "Bu özelliği kullanmak için gerekli role sahip değilsin.",
		"zh":    "您没有使用此功能所需的身份组。",
		"zh-TW": "您沒有使用此功能所需的身分組。",
		"fr":    "Vous n’avez pas le rôle requis pour utiliser cette fonctionnalité.",
		"ru":    "У вас нет необходимой роли для использования этой функции.",
		"ja":    "この機能を使うために必要なロールがありません。",
		"vi":    "Bạn không có vai trò cần thiết để sử dụng tính năng này.",
	},
	"dm.denied": {
		"en":    "You don't have the required role to use the bot in DMs.",
		"tr":    "Botu DM'den kullanmak için gerekli role sahip değilsin.",
		"zh":    "您没有通过私信使用机器人所需的身份组。",
		"zh-TW": "您沒有透過私訊使用機器人所需的身分組。",
		"fr":    "Vous n’avez pas le rôle requis pour utiliser le bot en message privé.",
		"ru":    "У вас нет необходимой роли для использования бота в личных сообщениях.",
		"ja":    "DMでボットを使うために必要なロールがありません。",
		"vi":    "Bạn không có vai trò cần thiết để dùng bot qua tin nhắn riêng.",
	},
	"owner.only": {
		"en":    "Only the user who created this can use these buttons.",
		"tr":    "Bu düğmeleri yalnızca oluşturan kullanıcı kullanabilir.",
		"zh":    "只有创建者可以使用这些按钮。",
		"zh-TW": "只有建立者可以使用這些按鈕。",
		"fr":    "Seul l’utilisateur qui a créé ceci peut utiliser ces boutons.",
		"ru":    "Эти кнопки может использовать только создатель.",
		"ja":    "これらのボタンは作成したユーザーのみ使用できます。",
		"vi":    "Chỉ người tạo mới có thể sử dụng các nút này.",
	},
	"video.channel_only": {
		"en":    "Video generation is only enabled in the configured video channel.",
		"tr":    "Video oluşturma yalnızca yapılandırılmış video kanalında etkindir.",
		"zh":    "视频生成仅在配置的视频频道中启用。",
		"zh-TW": "影片生成僅在設定的影片頻道中啟用。",
		"fr":    "La génération vidéo n’est activée que dans le salon vidéo configuré.",
		"ru":    "Генерация видео доступна только в настроенном видео-канале.",
		"ja":    "動画生成は設定された動画チャンネルでのみ有効です。",
		"vi":    "Tạo video chỉ được bật trong kênh video đã cấu hình.",
	},
	"image.channel_only": {
		"en":    "Image generation is only enabled in the configured image channel.",
		"tr":    "Görsel oluşturma yalnızca yapılandırılmış görsel kanalında etkindir.",
		"zh":    "图像生成仅在配置的图像频道中启用。",
		"zh-TW": "圖片生成僅在設定的圖片頻道中啟用。",
		"fr":    "La génération d’images n’est activée que dans le salon d’images configuré.",
		"ru":    "Генерация изображений доступна только в настроенном канале изображений.",
		"ja":    "画像生成は設定された画像チャンネルでのみ有効です。",
		"vi":    "Tạo ảnh chỉ được bật trong kênh ảnh đã cấu hình.",
	},
	"video.disabled": {
		"en":    "Video generation is disabled by the administrator.",
		"tr":    "Video oluşturma yönetici tarafından devre dışı bırakıldı.",
		"zh":    "视频生成已被管理员禁用。",
		"zh-TW": "影片生成已被管理員停用。",
		"fr":    "La génération vidéo est désactivée par l’administrateur.",
		"ru":    "Генерация видео отключена администратором.",
		"ja":    "動画生成は管理者によって無効にされています。",
		"vi":    "Tạo video đã bị quản trị viên tắt.",
	},
	"image.disabled": {
		"en":    "Image generation is disabled by the administrator.",
		"tr":    "Görsel oluşturma yönetici tarafından devre dışı bırakıldı.",
		"zh":    "图像生成已被管理员禁用。",
		"zh-TW": "圖片生成已被管理員停用。",
		"fr":    "La génération d’images est désactivée par l’administrateur.",
		"ru":    "Генерация изображений отключена администратором.",
		"ja":    "画像生成は管理者によって無効にされています。",
		"vi":    "Tạo ảnh đã bị quản trị viên tắt.",
	},
	"video.no_model": {
		"en":    "No Discord video model is configured.",
		"tr":    "Yapılandırılmış Discord video modeli yok.",
		"zh":    "未配置 Discord 视频模型。",
		"zh-TW": "未設定 Discord 影片模型。",
		"fr":    "Aucun modèle vidéo Discord n’est configuré.",
		"ru":    "Модель видео для Discord не настроена.",
		"ja":    "Discord用の動画モデルが設定されていません。",
		"vi":    "Chưa cấu hình mô hình video cho Discord.",
	},
	"image.no_model": {
		"en":    "No Discord image model is configured.",
		"tr":    "Yapılandırılmış Discord görsel modeli yok.",
		"zh":    "未配置 Discord 图像模型。",
		"zh-TW": "未設定 Discord 圖片模型。",
		"fr":    "Aucun modèle d’image Discord n’est configuré.",
		"ru":    "Модель изображений для Discord не настроена.",
		"ja":    "Discord用の画像モデルが設定されていません。",
		"vi":    "Chưa cấu hình mô hình ảnh cho Discord.",
	},
	"prompt.required": {
		"en":    "A prompt is required.",
		"tr":    "Bir istem (prompt) gerekli.",
		"zh":    "必须填写提示词。",
		"zh-TW": "必須填寫提示詞。",
		"fr":    "Un prompt est requis.",
		"ru":    "Необходимо указать промпт.",
		"ja":    "プロンプトを入力してください。",
		"vi":    "Cần nhập câu lệnh (prompt).",
	},
	"prompt.too_long": {
		"en":    "Prompt exceeds the {1}-character limit.",
		"tr":    "İstem {1} karakter sınırını aşıyor.",
		"zh":    "提示词超过了 {1} 个字符的限制。",
		"zh-TW": "提示詞超過了 {1} 個字元的限制。",
		"fr":    "Le prompt dépasse la limite de {1} caractères.",
		"ru":    "Промпт превышает ограничение в {1} символов.",
		"ja":    "プロンプトが {1} 文字の制限を超えています。",
		"vi":    "Câu lệnh vượt quá giới hạn {1} ký tự.",
	},
	"quality.required": {
		"en":    "Please choose a valid quality for this model. Allowed: {1}",
		"tr":    "Bu model için geçerli bir kalite seçin. İzin verilenler: {1}",
		"zh":    "请为此模型选择有效的画质。可选：{1}",
		"zh-TW": "請為此模型選擇有效的畫質。可選：{1}",
		"fr":    "Veuillez choisir une qualité valide pour ce modèle. Autorisé : {1}",
		"ru":    "Выберите допустимое качество для этой модели. Доступно: {1}",
		"ja":    "このモデルで有効な品質を選択してください。選択肢: {1}",
		"vi":    "Vui lòng chọn chất lượng hợp lệ cho mô hình này. Cho phép: {1}",
	},
	"quality.invalid": {
		"en":    "Quality \"{1}\" is not supported by this model. Allowed: {2}",
		"tr":    "Kalite \"{1}\" bu model tarafından desteklenmiyor. İzin verilenler: {2}",
		"zh":    "此模型不支持画质“{1}”。可选：{2}",
		"zh-TW": "此模型不支援畫質「{1}」。可選：{2}",
		"fr":    "La qualité « {1} » n’est pas prise en charge par ce modèle. Autorisé : {2}",
		"ru":    "Качество «{1}» не поддерживается этой моделью. Доступно: {2}",
		"ja":    "品質「{1}」はこのモデルでサポートされていません。選択肢: {2}",
		"vi":    "Chất lượng \"{1}\" không được mô hình này hỗ trợ. Cho phép: {2}",
	},
	"duration.required": {
		"en":    "Please choose a valid duration for this model. Allowed: {1}",
		"tr":    "Bu model için geçerli bir süre seçin. İzin verilenler: {1}",
		"zh":    "请为此模型选择有效的时长。可选：{1}",
		"zh-TW": "請為此模型選擇有效的時長。可選：{1}",
		"fr":    "Veuillez choisir une durée valide pour ce modèle. Autorisé : {1}",
		"ru":    "Выберите допустимую длительность для этой модели. Доступно: {1}",
		"ja":    "このモデルで有効な長さを選択してください。選択肢: {1}",
		"vi":    "Vui lòng chọn thời lượng hợp lệ cho mô hình này. Cho phép: {1}",
	},
	"duration.invalid": {
		"en":    "Duration {1}s is not supported by this model. Allowed: {2}",
		"tr":    "{1} sn süresi bu model tarafından desteklenmiyor. İzin verilenler: {2}",
		"zh":    "此模型不支持 {1} 秒时长。可选：{2}",
		"zh-TW": "此模型不支援 {1} 秒時長。可選：{2}",
		"fr":    "La durée de {1} s n’est pas prise en charge par ce modèle. Autorisé : {2}",
		"ru":    "Длительность {1} с не поддерживается этой моделью. Доступно: {2}",
		"ja":    "長さ {1} 秒はこのモデルでサポートされていません。選択肢: {2}",
		"vi":    "Thời lượng {1} giây không được mô hình này hỗ trợ. Cho phép: {2}",
	},
	"ratio.required": {
		"en":    "Please choose a valid aspect ratio for this model. Allowed: {1}",
		"tr":    "Bu model için geçerli bir en-boy oranı seçin. İzin verilenler: {1}",
		"zh":    "请为此模型选择有效的宽高比。可选：{1}",
		"zh-TW": "請為此模型選擇有效的長寬比。可選：{1}",
		"fr":    "Veuillez choisir un rapport d’aspect valide pour ce modèle. Autorisé : {1}",
		"ru":    "Выберите допустимое соотношение сторон для этой модели. Доступно: {1}",
		"ja":    "このモデルで有効なアスペクト比を選択してください。選択肢: {1}",
		"vi":    "Vui lòng chọn tỷ lệ khung hình hợp lệ cho mô hình này. Cho phép: {1}",
	},
	"ratio.invalid": {
		"en":    "Aspect ratio \"{1}\" is not supported by this model. Allowed: {2}",
		"tr":    "En-boy oranı \"{1}\" bu model tarafından desteklenmiyor. İzin verilenler: {2}",
		"zh":    "此模型不支持宽高比“{1}”。可选：{2}",
		"zh-TW": "此模型不支援長寬比「{1}」。可選：{2}",
		"fr":    "Le rapport d’aspect « {1} » n’est pas pris en charge par ce modèle. Autorisé : {2}",
		"ru":    "Соотношение сторон «{1}» не поддерживается этой моделью. Доступно: {2}",
		"ja":    "アスペクト比「{1}」はこのモデルでサポートされていません。選択肢: {2}",
		"vi":    "Tỷ lệ khung hình \"{1}\" không được mô hình này hỗ trợ. Cho phép: {2}",
	},
	"attachments.invalid": {
		"en":    "Only supported image, audio or video files within the model limits can be attached.",
		"tr":    "Yalnızca model sınırları içindeki desteklenen görsel, ses veya video dosyaları eklenebilir.",
		"zh":    "只能附加模型限制内受支持的图像、音频或视频文件。",
		"zh-TW": "只能附加模型限制內支援的圖片、音訊或影片檔案。",
		"fr":    "Seuls les fichiers image, audio ou vidéo pris en charge et dans les limites du modèle peuvent être joints.",
		"ru":    "Можно прикреплять только поддерживаемые изображения, аудио и видео в пределах лимитов модели.",
		"ja":    "モデルの上限内にある対応画像・音声・動画ファイルのみ添付できます。",
		"vi":    "Chỉ có thể đính kèm tệp ảnh, âm thanh hoặc video được hỗ trợ trong giới hạn của mô hình.",
	},
	"references.too_many": {
		"en":    "Too many references: this model accepts at most {1} image(s), {2} audio and {3} video(s).",
		"tr":    "Çok fazla referans: bu model en fazla {1} görsel, {2} ses ve {3} video kabul eder.",
		"zh":    "参考文件过多：此模型最多接受 {1} 张图像、{2} 个音频和 {3} 个视频。",
		"zh-TW": "參考檔案過多：此模型最多接受 {1} 張圖片、{2} 個音訊和 {3} 個影片。",
		"fr":    "Trop de références : ce modèle accepte au maximum {1} image(s), {2} audio et {3} vidéo(s).",
		"ru":    "Слишком много референсов: модель принимает не более {1} изображений, {2} аудио и {3} видео.",
		"ja":    "参照が多すぎます：このモデルは最大 {1} 枚の画像、{2} 個の音声、{3} 本の動画に対応します。",
		"vi":    "Quá nhiều tệp tham chiếu: mô hình này chỉ nhận tối đa {1} ảnh, {2} âm thanh và {3} video.",
	},
	"generation.waiting": {
		"en":    "You already have an active generation. Waiting for it to finish before starting this one...",
		"tr":    "Zaten devam eden bir oluşturman var. Bu isteği başlatmadan önce öncekinin bitmesi bekleniyor...",
		"zh":    "您已有一个进行中的生成任务，正在等待其完成后开始新的请求...",
		"zh-TW": "您已有一個進行中的生成任務，正在等待其完成後開始新的請求...",
		"fr":    "Vous avez déjà une génération en cours. En attente de sa fin avant de démarrer celle-ci...",
		"ru":    "У вас уже есть активная генерация. Ожидаем её завершения перед запуском новой...",
		"ja":    "すでに生成が進行中です。完了を待ってから新しい生成を開始します...",
		"vi":    "Bạn đang có một tác vụ tạo đang chạy. Đang chờ tác vụ đó hoàn tất trước khi bắt đầu yêu cầu mới...",
	},
	"media.processing": {
		"en":    "Processing your request...",
		"tr":    "İsteğiniz işleniyor...",
		"zh":    "正在处理您的请求...",
		"zh-TW": "正在處理您的請求...",
		"fr":    "Traitement de votre demande...",
		"ru":    "Обрабатываем ваш запрос...",
		"ja":    "リクエストを処理しています...",
		"vi":    "Đang xử lý yêu cầu của bạn...",
	},
	"video.generating_title": {
		"en":    "Video generation started",
		"tr":    "Video oluşturma başladı",
		"zh":    "视频生成已开始",
		"zh-TW": "影片生成已開始",
		"fr":    "Génération vidéo lancée",
		"ru":    "Генерация видео началась",
		"ja":    "動画生成を開始しました",
		"vi":    "Đã bắt đầu tạo video",
	},
	"video.ready_title": {
		"en":    "Video ready",
		"tr":    "Video hazır",
		"zh":    "视频已就绪",
		"zh-TW": "影片已就緒",
		"fr":    "Vidéo prête",
		"ru":    "Видео готово",
		"ja":    "動画が完成しました",
		"vi":    "Video đã sẵn sàng",
	},
	"video.failed_title": {
		"en":    "Video generation failed",
		"tr":    "Video oluşturma başarısız",
		"zh":    "视频生成失败",
		"zh-TW": "影片生成失敗",
		"fr":    "Échec de la génération vidéo",
		"ru":    "Не удалось создать видео",
		"ja":    "動画生成に失敗しました",
		"vi":    "Tạo video thất bại",
	},
	"image.ready_title": {
		"en":    "Image ready",
		"tr":    "Görsel hazır",
		"zh":    "图像已就绪",
		"zh-TW": "圖片已就緒",
		"fr":    "Image prête",
		"ru":    "Изображение готово",
		"ja":    "画像が完成しました",
		"vi":    "Ảnh đã sẵn sàng",
	},
	"image.failed_title": {
		"en":    "Image generation failed",
		"tr":    "Görsel oluşturma başarısız",
		"zh":    "图像生成失败",
		"zh-TW": "圖片生成失敗",
		"fr":    "Échec de la génération d’image",
		"ru":    "Не удалось создать изображение",
		"ja":    "画像生成に失敗しました",
		"vi":    "Tạo ảnh thất bại",
	},
	"label.prompt": {
		"en": "Prompt", "tr": "İstem", "zh": "提示词", "zh-TW": "提示詞",
		"fr": "Prompt", "ru": "Промпт", "ja": "プロンプト", "vi": "Câu lệnh",
	},
	"label.model": {
		"en": "Model", "tr": "Model", "zh": "模型", "zh-TW": "模型",
		"fr": "Modèle", "ru": "Модель", "ja": "モデル", "vi": "Mô hình",
	},
	"label.quality": {
		"en": "Quality", "tr": "Kalite", "zh": "画质", "zh-TW": "畫質",
		"fr": "Qualité", "ru": "Качество", "ja": "品質", "vi": "Chất lượng",
	},
	"label.duration": {
		"en": "Duration", "tr": "Süre", "zh": "时长", "zh-TW": "時長",
		"fr": "Durée", "ru": "Длительность", "ja": "長さ", "vi": "Thời lượng",
	},
	"label.ratio": {
		"en": "Aspect ratio", "tr": "En-boy oranı", "zh": "宽高比", "zh-TW": "長寬比",
		"fr": "Rapport d’aspect", "ru": "Соотношение сторон", "ja": "アスペクト比", "vi": "Tỷ lệ khung hình",
	},
	"label.size": {
		"en": "Size", "tr": "Boyut", "zh": "大小", "zh-TW": "大小",
		"fr": "Taille", "ru": "Размер", "ja": "サイズ", "vi": "Kích thước",
	},
	"label.status": {
		"en": "Status", "tr": "Durum", "zh": "状态", "zh-TW": "狀態",
		"fr": "Statut", "ru": "Статус", "ja": "ステータス", "vi": "Trạng thái",
	},
	"status.generating": {
		"en": "Generating...", "tr": "Oluşturuluyor...", "zh": "生成中...", "zh-TW": "生成中...",
		"fr": "Génération...", "ru": "Генерация...", "ja": "生成中...", "vi": "Đang tạo...",
	},
	"status.ready": {
		"en": "Ready", "tr": "Hazır", "zh": "已就绪", "zh-TW": "已就緒",
		"fr": "Prêt", "ru": "Готово", "ja": "完了", "vi": "Sẵn sàng",
	},
	"video.large_note": {
		"en":    "The video exceeds the Discord upload limit; use the link to watch it.",
		"tr":    "Video Discord yükleme sınırını aşıyor; izlemek için bağlantıyı kullan.",
		"zh":    "视频超过 Discord 上传限制，请使用链接观看。",
		"zh-TW": "影片超過 Discord 上傳限制，請使用連結觀看。",
		"fr":    "La vidéo dépasse la limite d’envoi de Discord ; utilisez le lien pour la regarder.",
		"ru":    "Видео превышает лимит загрузки Discord; используйте ссылку для просмотра.",
		"ja":    "動画がDiscordのアップロード上限を超えています。リンクから視聴してください。",
		"vi":    "Video vượt quá giới hạn tải lên của Discord; hãy dùng liên kết để xem.",
	},
	"video.only_owner_hint": {
		"en":    "Only <@{1}> can use these buttons.",
		"tr":    "Bu düğmeleri yalnızca <@{1}> kullanabilir.",
		"zh":    "只有 <@{1}> 可以使用这些按钮。",
		"zh-TW": "只有 <@{1}> 可以使用這些按鈕。",
		"fr":    "Seul <@{1}> peut utiliser ces boutons.",
		"ru":    "Эти кнопки может использовать только <@{1}>.",
		"ja":    "これらのボタンは <@{1}> のみ使用できます。",
		"vi":    "Chỉ <@{1}> mới có thể sử dụng các nút này.",
	},
	"video.no_longer": {
		"en":    "The generated video is no longer available.",
		"tr":    "Oluşturulan video artık kullanılamıyor.",
		"zh":    "生成的视频已不可用。",
		"zh-TW": "生成的影片已無法使用。",
		"fr":    "La vidéo générée n’est plus disponible.",
		"ru":    "Созданное видео больше недоступно.",
		"ja":    "生成された動画は利用できなくなりました。",
		"vi":    "Video đã tạo không còn khả dụng.",
	},
	"video.dm_unavailable": {
		"en":    "Could not open a direct message channel. Allow DMs from server members and try again.",
		"tr":    "Direkt mesaj kanalı açılamadı. Sunucu üyelerinden DM alınmasına izin verip tekrar deneyin.",
		"zh":    "无法打开私信频道。请允许服务器成员发送私信后重试。",
		"zh-TW": "無法開啟私訊頻道。請允許伺服器成員傳送私訊後重試。",
		"fr":    "Impossible d’ouvrir un message privé. Autorisez les MP des membres du serveur et réessayez.",
		"ru":    "Не удалось открыть личные сообщения. Разрешите ЛС от участников сервера и попробуйте снова.",
		"ja":    "DMチャンネルを開けませんでした。サーバーメンバーからのDMを許可して再試行してください。",
		"vi":    "Không thể mở kênh tin nhắn riêng. Hãy cho phép thành viên máy chủ nhắn tin riêng và thử lại.",
	},
	"video.dm_sent": {
		"en":    "The video was sent to your DMs.",
		"tr":    "Video DM kutuna gönderildi.",
		"zh":    "视频已发送到您的私信。",
		"zh-TW": "影片已傳送到您的私訊。",
		"fr":    "La vidéo a été envoyée dans vos MP.",
		"ru":    "Видео отправлено вам в личные сообщения.",
		"ja":    "動画をDMに送信しました。",
		"vi":    "Video đã được gửi vào tin nhắn riêng của bạn.",
	},
	"video.dm_sent_link": {
		"en":    "The video link was sent to your DMs.",
		"tr":    "Video bağlantısı DM kutuna gönderildi.",
		"zh":    "视频链接已发送到您的私信。",
		"zh-TW": "影片連結已傳送到您的私訊。",
		"fr":    "Le lien de la vidéo a été envoyé dans vos MP.",
		"ru":    "Ссылка на видео отправлена вам в личные сообщения.",
		"ja":    "動画のリンクをDMに送信しました。",
		"vi":    "Liên kết video đã được gửi vào tin nhắn riêng của bạn.",
	},
	"guide.chat.title": {
		"en": "Chat channel", "tr": "Sohbet kanalı", "zh": "聊天频道", "zh-TW": "聊天頻道",
		"fr": "Salon de discussion", "ru": "Канал чата", "ja": "チャットチャンネル", "vi": "Kênh trò chuyện",
	},
	"guide.image.title": {
		"en": "Image channel", "tr": "Görsel kanalı", "zh": "图像频道", "zh-TW": "圖片頻道",
		"fr": "Salon d’images", "ru": "Канал изображений", "ja": "画像チャンネル", "vi": "Kênh ảnh",
	},
	"guide.video.title": {
		"en": "Video channel", "tr": "Video kanalı", "zh": "视频频道", "zh-TW": "影片頻道",
		"fr": "Salon vidéo", "ru": "Видео-канал", "ja": "動画チャンネル", "vi": "Kênh video",
	},
	"guide.both.title": {
		"en": "Image and video channel", "tr": "Görsel ve video kanalı", "zh": "图像与视频频道", "zh-TW": "圖片與影片頻道",
		"fr": "Salon d’images et de vidéos", "ru": "Канал изображений и видео", "ja": "画像・動画チャンネル", "vi": "Kênh ảnh và video",
	},
	"guide.chat.body": {
		"en":    "Send normal messages here or mention the bot to receive AI replies.",
		"tr":    "Yapay zekâ yanıtı almak için buraya normal mesaj yaz veya botu etiketle.",
		"zh":    "在此发送普通消息或提及机器人即可获得 AI 回复。",
		"zh-TW": "在此傳送一般訊息或提及機器人即可獲得 AI 回覆。",
		"fr":    "Envoyez des messages normaux ici ou mentionnez le bot pour recevoir des réponses IA.",
		"ru":    "Отправляйте сюда обычные сообщения или упомяните бота, чтобы получить ответ ИИ.",
		"ja":    "ここに通常のメッセージを送るかボットをメンションするとAIが返信します。",
		"vi":    "Gửi tin nhắn thường tại đây hoặc nhắc đến bot để nhận phản hồi AI.",
	},
	"guide.image.body": {
		"en":    "Send a prompt here to generate an image directly. You can also use `{1}imagine <prompt>` or `/imagine`. Options: `--quality <value> --ratio <ratio>`.",
		"tr":    "Doğrudan görsel oluşturmak için buraya bir istem yaz. Ayrıca `{1}imagine <istem>` veya `/imagine` kullanabilirsin. Seçenekler: `--quality <değer> --ratio <oran>`.",
		"zh":    "在此直接发送提示词即可生成图像。也可以使用 `{1}imagine <提示词>` 或 `/imagine`。选项：`--quality <值> --ratio <比例>`。",
		"zh-TW": "在此直接傳送提示詞即可生成圖片。也可以使用 `{1}imagine <提示詞>` 或 `/imagine`。選項：`--quality <值> --ratio <比例>`。",
		"fr":    "Envoyez un prompt ici pour générer une image directement. Vous pouvez aussi utiliser `{1}imagine <prompt>` ou `/imagine`. Options : `--quality <valeur> --ratio <ratio>`.",
		"ru":    "Отправьте сюда промпт, чтобы сразу создать изображение. Также можно использовать `{1}imagine <промпт>` или `/imagine`. Опции: `--quality <значение> --ratio <соотношение>`.",
		"ja":    "ここにプロンプトを送ると画像を直接生成します。`{1}imagine <プロンプト>` や `/imagine` も使えます。オプション: `--quality <値> --ratio <比率>`。",
		"vi":    "Gửi câu lệnh tại đây để tạo ảnh trực tiếp. Bạn cũng có thể dùng `{1}imagine <câu lệnh>` hoặc `/imagine`. Tùy chọn: `--quality <giá trị> --ratio <tỷ lệ>`.",
	},
	"guide.video.body": {
		"en":    "Send a prompt here to generate a video directly. You can also use `{1}video <prompt>` or `/video`. Options: `--quality <value> --duration <seconds> --ratio <ratio>`; attach start/end frames and references as needed.",
		"tr":    "Doğrudan video oluşturmak için buraya bir istem yaz. Ayrıca `{1}video <istem>` veya `/video` kullanabilirsin. Seçenekler: `--quality <değer> --duration <saniye> --ratio <oran>`; gerektiğinde başlangıç/bitiş karesi ve referans ekle.",
		"zh":    "在此直接发送提示词即可生成视频。也可以使用 `{1}video <提示词>` 或 `/video`。选项：`--quality <值> --duration <秒> --ratio <比例>`；可附加首尾帧和参考文件。",
		"zh-TW": "在此直接傳送提示詞即可生成影片。也可以使用 `{1}video <提示詞>` 或 `/video`。選項：`--quality <值> --duration <秒> --ratio <比例>`；可附加首尾影格和參考檔案。",
		"fr":    "Envoyez un prompt ici pour générer une vidéo directement. Vous pouvez aussi utiliser `{1}video <prompt>` ou `/video`. Options : `--quality <valeur> --duration <secondes> --ratio <ratio>` ; joignez des images de début/fin et des références si besoin.",
		"ru":    "Отправьте сюда промпт, чтобы сразу создать видео. Также можно использовать `{1}video <промпт>` или `/video`. Опции: `--quality <значение> --duration <секунды> --ratio <соотношение>`; при необходимости прикрепите начальный/конечный кадр и референсы.",
		"ja":    "ここにプロンプトを送ると動画を直接生成します。`{1}video <プロンプト>` や `/video` も使えます。オプション: `--quality <値> --duration <秒> --ratio <比率>`。必要に応じて開始/終了フレームや参照を添付してください。",
		"vi":    "Gửi câu lệnh tại đây để tạo video trực tiếp. Bạn cũng có thể dùng `{1}video <câu lệnh>` hoặc `/video`. Tùy chọn: `--quality <giá trị> --duration <giây> --ratio <tỷ lệ>`; đính kèm khung đầu/cuối và tệp tham chiếu nếu cần.",
	},
	"guide.video.disabled": {
		"en":    "Video generation is disabled.",
		"tr":    "Video oluşturma devre dışı.",
		"zh":    "视频生成已禁用。",
		"zh-TW": "影片生成已停用。",
		"fr":    "La génération vidéo est désactivée.",
		"ru":    "Генерация видео отключена.",
		"ja":    "動画生成は無効です。",
		"vi":    "Tạo video đang tắt.",
	},
	"error.models_failed": {
		"en":    "Could not load the model list. Please try again later.",
		"tr":    "Model listesi alınamadı. Lütfen daha sonra tekrar deneyin.",
		"zh":    "无法获取模型列表，请稍后再试。",
		"zh-TW": "無法取得模型列表，請稍後再試。",
		"fr":    "Impossible de charger la liste des modèles. Veuillez réessayer plus tard.",
		"ru":    "Не удалось загрузить список моделей. Попробуйте позже.",
		"ja":    "モデル一覧を取得できませんでした。しばらくしてからお試しください。",
		"vi":    "Không thể tải danh sách mô hình. Vui lòng thử lại sau.",
	},
	"video.settings_help": {
		"en":    "Available options — quality: {1} | duration: {2}s | ratio: {3}",
		"tr":    "Kullanılabilir seçenekler — kalite: {1} | süre: {2}sn | oran: {3}",
		"zh":    "可用选项 — 画质：{1} | 时长：{2} 秒 | 比例：{3}",
		"zh-TW": "可用選項 — 畫質：{1} | 時長：{2} 秒 | 比例：{3}",
		"fr":    "Options disponibles — qualité : {1} | durée : {2} s | ratio : {3}",
		"ru":    "Доступные опции — качество: {1} | длительность: {2} с | соотношение: {3}",
		"ja":    "利用可能なオプション — 品質: {1} | 長さ: {2}秒 | 比率: {3}",
		"vi":    "Tùy chọn khả dụng — chất lượng: {1} | thời lượng: {2} giây | tỷ lệ: {3}",
	},
}

func formatBotText(template string, args ...any) string {
	for index, arg := range args {
		placeholder := fmt.Sprintf("{%d}", index+1)
		template = strings.ReplaceAll(template, placeholder, fmt.Sprint(arg))
	}
	return template
}

// botText returns the localized string for key in one of the eight site
// languages. Unknown keys or missing translations fall back to English and then
// to the key itself.
func botText(lang, key string, args ...any) string {
	lang = NormalizeBotLanguage(lang)
	translations, ok := botCatalog[key]
	if !ok {
		return formatBotText(key, args...)
	}
	value := translations[lang]
	if value == "" {
		value = translations["en"]
	}
	if value == "" {
		value = key
	}
	return formatBotText(value, args...)
}

// instructionMessageMarker is the invisible suffix stored on the pinned guide
// embed so the bot can recognise (and migrate) its own messages without showing
// any marker text to users.
const instructionMessageMarker = "\u200b\u200c\u200b\u200c\u200b\u200c"

// legacyInstructionMarker is the old visible marker. It is still recognised so
// previously posted guides are replaced and cleaned up.
const legacyInstructionMarker = "discordbot-instructions-v1"
