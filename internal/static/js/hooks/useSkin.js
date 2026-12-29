/** 目前的介面風格；預設風格回空字串，方便直接用 skin && … 判斷。切換風格時會重新渲染。 */
function useSkin() {
  const [skin, setSkinState] = useState(readSkin);
  useEffect(() => {
    const update = () => setSkinState(readSkin());
    window.addEventListener(SKIN_CHANGED_EVENT, update);
    return () => window.removeEventListener(SKIN_CHANGED_EVENT, update);
  }, []);
  return skin === 'default' ? '' : skin;
}
