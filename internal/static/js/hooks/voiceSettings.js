// 語音輸入的設定：讀寫 /settings/voice、辨識服務的說明文字，以及能不能錄音的判斷。
// 開關在「設定 → 外掛」，欄位說明見 docs/spec/plugins.md。測試：scripts/voice-input.test.cjs。

const VOICE_SETTINGS_EVENT = 'miniapp:voice-settings';

/** 依建議順序排列；伺服器不會照這個順序自動換服務。 */
const VOICE_PROVIDERS = [
  {
    id: 'antigravity', name: 'Antigravity 訂閱', tag: '建議', tone: 'accent',
    when: '實測最準，不需要 API key。要先在伺服器安裝並登入 agy。',
    sentTo: 'Google',
    privacy: '錄音由伺服器上的 agy 送到 Google，會用掉 Antigravity 的額度。個人帳號的資料可能用於改進產品，也可能有人工審閱，可以在 Antigravity 的設定關閉。',
  },
  {
    id: 'gemini', name: 'Gemini API', tag: '可免費', tone: 'neutral',
    when: '不能用 Antigravity 時的免費選擇。可能漏字，例如漏掉「不要」，送出前要看過。',
    sentTo: 'Google',
    privacy: '錄音會送到 Google 的 Gemini API。免費版的資料會用於改進產品，也可能有人工審閱。',
  },
  {
    id: 'openrouter', name: 'OpenRouter', tag: '付費', tone: 'neutral',
    when: '沒有 Gemini key，或想比 Gemini 更準時選它。要先儲值。',
    sentTo: 'OpenRouter',
    privacy: '錄音會送到 OpenRouter，再由它轉給提供模型的廠商，依用量收費。',
  },
];

function voiceProvider(id) {
  return VOICE_PROVIDERS.find((p) => p.id === id) || VOICE_PROVIDERS[0];
}

/** 瀏覽器只在 HTTPS 或 localhost 開放麥克風。 */
function voiceRecordable() {
  return !!(window.isSecureContext && navigator.mediaDevices?.getUserMedia && window.MediaRecorder);
}

function voiceButtonVisible({ settings, guest, inputMode, recordable }) {
  return !!(settings?.enabled && settings.ready && !guest && inputMode !== 'shell' && recordable);
}

/** 設定頁不能試錄的原因；可以試錄時是空字串。 */
function voiceTestBlock({ settings, dirty, secure, recordable }) {
  if (!secure) return '這個網址不是 HTTPS，瀏覽器不開放麥克風。';
  if (!recordable) return '這個瀏覽器不支援錄音。';
  if (dirty) return '有未儲存的變更，請先儲存再試錄。';
  if (!settings.ready) return '選擇的服務還沒設定好。';
  if (!settings.enabled) return '請先回外掛頁開啟語音輸入。';
  return '';
}

/** 表單草稿：詞彙一行一個，key 欄位只放新輸入的值。 */
function voiceDraft(s) {
  return {
    provider: s.provider,
    antigravity: { model: s.antigravity.model },
    gemini: { model: s.gemini.model, language: s.gemini.language, apiKey: '' },
    openrouter: { model: s.openrouter.model, language: s.openrouter.language, context: s.openrouter.context, apiKey: '' },
    vocabulary: s.vocabulary.join('\n'),
    taiwan: s.taiwan,
  };
}

function voiceDirty(settings, draft) {
  return JSON.stringify(voiceDraft(settings)) !== JSON.stringify(draft);
}

/** PUT 的內容。各服務的欄位都送，切換服務時才不會丟掉已輸入的值；key 沒填就不帶，代表沿用。 */
function voicePatch(draft) {
  const withKey = ({ apiKey, ...rest }) => (apiKey.trim() ? { ...rest, apiKey: apiKey.trim() } : rest);
  return {
    ...draft,
    gemini: withKey(draft.gemini),
    openrouter: withKey(draft.openrouter),
    vocabulary: draft.vocabulary.split('\n').map((term) => term.trim()).filter(Boolean),
  };
}

// 換會話時聊天畫面會重新掛載，先用上次的設定，麥克風按鈕才不會閃一下。
let voiceSettingsCache = null;

async function requestVoiceSettings(patch) {
  const res = await apiFetch('/settings/voice', patch && {
    method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch),
  });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw Object.assign(new Error(body.error || (patch ? '語音設定沒有儲存' : '讀不到語音設定')), { field: body.field });
  }
  voiceSettingsCache = body;
  window.dispatchEvent(new CustomEvent(VOICE_SETTINGS_EVENT));
  return body;
}

/** 目前的語音設定；任何一處儲存後，所有畫面一起更新。 */
function useVoiceSettings(enabled = true) {
  const [settings, setSettings] = useState(voiceSettingsCache);
  const [error, setError] = useState('');
  const load = useCallback(() => {
    setError('');
    return requestVoiceSettings().catch((err) => setError(err.message || '讀不到語音設定'));
  }, []);
  useEffect(() => {
    if (!enabled) return undefined;
    const sync = () => setSettings(voiceSettingsCache);
    window.addEventListener(VOICE_SETTINGS_EVENT, sync);
    load();
    return () => window.removeEventListener(VOICE_SETTINGS_EVENT, sync);
  }, [enabled, load]);
  return { settings, error, load };
}
