import React, { useState } from 'react';
import { useRemoteStatic } from '../context/RemoteContext';
import { MessageIcon } from '../components/Icons';
import { parsePairingInput } from '../services/storage';
import { useMessages } from '../i18n/LanguageProvider';
import { logicMessages } from '../i18n/messages/logic';

export const PairingScreen: React.FC = () => {
  const t = useMessages(logicMessages);
  const {
    connectionState,
    connectionMessage,
    authError,
    pairingError,
    pairingInProgress,
    rememberDevice,
    setRememberDevice,
    credentialNotice,
    pairWithToken,
    clearAuth
  } = useRemoteStatic();
  const [pairingInput, setPairingInput] = useState('');
  const [pairingInputError, setPairingInputError] = useState<string | null>(null);

  const pairingBusy = pairingInProgress && (connectionState === 'connecting' || connectionState === 'reconnecting');
  const pairingFeedback = pairingInputError || pairingError || (connectionState === 'auth_failed' ? authError : null);
  const showStatus = pairingInProgress && connectionState !== 'auth_failed';

  const submitPairing = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (pairingBusy) return;
    const result = parsePairingInput(pairingInput);
    if (!result.token) {
      setPairingInputError(result.error || t.pairingCodeShortInvalid);
      return;
    }
    setPairingInputError(null);
    pairWithToken(result.token);
  };

  return (
    <main className="pairing-screen">
      <section className="pairing-panel" aria-labelledby="pairing-title">
        <div className="pairing-brand" aria-hidden="true"><span>D</span></div>
        <p className="eyebrow">mcode</p>
        <h1 id="pairing-title" className="pairing-title">
          {connectionState === 'auth_failed' ? t.pairingCredentialsInvalid : t.connectYourMac}
        </h1>
        <p className="pairing-copy">
          {connectionState === 'auth_failed'
            ? t.repairWithNewCodeHint
            : t.enterCodeOrLinkHint}
        </p>

        {credentialNotice && <p className="inline-alert inline-alert--warning" role="status">{credentialNotice}</p>}

        <form onSubmit={submitPairing} className="pairing-form" aria-busy={pairingBusy}>
          <label htmlFor="pairing-input" className="settings-label">{t.pairingCodeOrLinkLabel}</label>
          <input
            id="pairing-input"
            type="text"
            value={pairingInput}
            onChange={(event) => {
              setPairingInput(event.target.value);
              if (pairingInputError) setPairingInputError(null);
            }}
            placeholder={t.pairingCodePlaceholder}
            autoComplete="off"
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            enterKeyHint="go"
            aria-invalid={Boolean(pairingFeedback)}
            className="pairing-input select-text"
          />
          <label className="settings-checkbox">
            <input type="checkbox" checked={rememberDevice} onChange={(event) => setRememberDevice(event.target.checked)} disabled={pairingBusy} />
            <span>{t.rememberThisDevice}</span>
          </label>
          {pairingFeedback && <p className="settings-error" role="alert">{pairingFeedback}</p>}
          {showStatus && <p className="settings-note" role="status" aria-live="polite">{connectionState === 'reconnecting' ? t.retryingConnection(connectionMessage) : t.connectingToMacWait}</p>}
          <div className="pairing-actions">
            <button type="submit" className="primary-button primary-button--wide" disabled={pairingBusy || !pairingInput.trim()}>{pairingBusy ? t.pairingBusy : t.connectAction}</button>
            <button type="button" className="secondary-button" onClick={() => { setPairingInput(''); setPairingInputError(null); clearAuth(); }}>{t.clearAction}</button>
          </div>
        </form>

        <div className="pairing-help">
          <span className="pairing-help__icon"><MessageIcon className="h-4 w-4" /></span>
          <div><p className="font-semibold">{t.getPairingCodeOnMac}</p><p>{t.pairingCodeSteps}</p></div>
        </div>
      </section>
    </main>
  );
};

