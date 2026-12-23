// 回合進行中送出時，決定走插話、排隊，或維持原本行為。

function steerTurnActive(state) {
  return state === 'THINKING' || state === 'STREAMING';
}

/** 支援插話、回合正在跑、且使用者沒改選排隊時，預設插話。 */
function shouldSteerSend({ steerSupported, state, preferQueue }) {
  return !!steerSupported && steerTurnActive(state) && !preferQueue;
}

function steerComposerHint({ steerSupported, state, preferQueue, canQueue }) {
  if (!canQueue) return '';
  if (!steerSupported) return '這個 agent 不能插話，送出會排入佇列';
  if (!steerTurnActive(state)) return '目前不能插話，送出會排入佇列';
  if (preferQueue) return '這則會排入佇列，等這一輪結束再送';
  return '送出會插話給正在跑的 agent';
}

function steerSendLabel({ canQueue, steerSupported, state, preferQueue }) {
  if (shouldSteerSend({ steerSupported, state, preferQueue })) return '插話';
  if (canQueue) return '排入佇列';
  return '送出';
}
