import { useEffect, useMemo, useState } from 'react';
import { useRemoteCall } from '../../context/useRemoteCall';
import { useMessages } from '../../i18n/LanguageProvider';
import { commonMessages } from '../../i18n/messages/common';
import { settingsSectionsMessages } from '../../i18n/messages/settingsSections';
import type { RemoteSkillSummary, RemoteSkillsListResult } from '../../types/generated';
import { SettingsSection } from './SettingsLayout';

export function SkillsSettings({ projectID }: { projectID: string | null }) {
  const t = useMessages(settingsSectionsMessages);
  const tc = useMessages(commonMessages);
  const { call } = useRemoteCall();
  const [skills, setSkills] = useState<RemoteSkillSummary[] | null>(null);
  const [error, setError] = useState('');
  const [reload, setReload] = useState(0);
  const [agent, setAgent] = useState('');
  const [query, setQuery] = useState('');

  useEffect(() => {
    let active = true;
    setSkills(null);
    setError('');
    void call<RemoteSkillsListResult>('skills.list', projectID ? { projectID } : {})
      .then((result) => { if (active) setSkills(result.skills); })
      .catch((err) => { if (active) setError(err instanceof Error ? err.message : t.loadSkillsFailed); });
    return () => { active = false; };
  }, [call, projectID, reload, t]);

  const agents = useMemo(() => [...new Set((skills ?? []).map((skill) => skill.agent))].filter(Boolean), [skills]);
  const selectedAgent = agents.includes(agent) ? agent : '';
  const visibleSkills = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const entries = new Map<string, { skill: RemoteSkillSummary; agents: Set<string>; disabled: boolean }>();
    for (const skill of skills ?? []) {
      if (selectedAgent && skill.agent !== selectedAgent) continue;
      if (needle && !`${skill.name} ${skill.description}`.toLowerCase().includes(needle)) continue;
      const identity = JSON.stringify([skill.scope, skill.name.toLowerCase(), skill.digest || skill.agent]);
      const existing = entries.get(identity);
      if (existing) {
        existing.agents.add(skill.agent);
        existing.disabled &&= skill.disabled;
      } else {
        entries.set(identity, { skill, agents: new Set([skill.agent]), disabled: skill.disabled });
      }
    }
    return [...entries.entries()];
  }, [query, selectedAgent, skills]);

  return (
    <SettingsSection title={t.installedSkillsTitle}>
      <div data-settings-item="skills-list" className="settings-row flex flex-wrap items-center gap-2">
        <input type="search" aria-label={t.searchSkills} placeholder={t.searchSkills} className="settings-input min-w-0 flex-1" value={query} onChange={(event) => setQuery(event.target.value)} />
        <select aria-label={t.filterSkillsByAgent} className="settings-input" value={selectedAgent} onChange={(event) => setAgent(event.target.value)}>
          <option value="">{t.allAgents}</option>
          {agents.map((item) => <option key={item} value={item}>{item}</option>)}
        </select>
      </div>
      {error ? (
        <div className="settings-row" role="alert">
          <p className="settings-row-error">{error}</p>
          <button type="button" className="secondary-button settings-inline-button" onClick={() => setReload((id) => id + 1)}>{tc.retry}</button>
        </div>
      ) : !skills || visibleSkills.length === 0 ? (
        <p className="settings-row settings-row-desc" role="status">{skills ? t.noMatchingSkills : t.loadingSkills}</p>
      ) : (
        <ul>
          {visibleSkills.map(([key, entry]) => (
            <li key={key} className="settings-row">
              <div className="settings-row-main min-w-0">
                <div className="settings-row-title break-words">{entry.skill.name}</div>
                {entry.skill.description && <p className="settings-row-desc break-words">{entry.skill.description}</p>}
                <p className="settings-row-desc">
                  {[...entry.agents].filter(Boolean).join(' / ')}
                  {entry.skill.scope === 'project' ? t.projectTag : ''}
                  {entry.disabled ? t.disabledTag : ''}
                </p>
              </div>
            </li>
          ))}
        </ul>
      )}
    </SettingsSection>
  );
}
