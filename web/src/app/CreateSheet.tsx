import React from 'react';
import { SheetFrame } from '../components/sheet/SheetFrame';
import { XMarkIcon } from '../components/Icons';
import { useMessages } from '../i18n/LanguageProvider';
import { logicMessages } from '../i18n/messages/logic';

type Props = {
  createKind: 'task' | 'goal' | 'thread' | null;
  setCreateKind: React.Dispatch<React.SetStateAction<'task' | 'goal' | 'thread' | null>>;
  createBusy: boolean;
  createProjectID: string;
  setCreateProjectID: React.Dispatch<React.SetStateAction<string>>;
  projects: { id: string; name: string }[];
  createTitle: string;
  setCreateTitle: React.Dispatch<React.SetStateAction<string>>;
  createNotes: string;
  setCreateNotes: React.Dispatch<React.SetStateAction<string>>;
  createError: string | null;
  kanbanWritesBlocked: boolean;
  submitCreate: (event: React.FormEvent<HTMLFormElement>) => void;
};

export const CreateSheet: React.FC<Props> = ({ createKind, setCreateKind, createBusy, createProjectID, setCreateProjectID, projects, createTitle, setCreateTitle, createNotes, setCreateNotes, createError, kanbanWritesBlocked, submitCreate }) => {
  const t = useMessages(logicMessages);
  return (
    <>
      {(createKind === 'task' || createKind === 'goal') && (
        <SheetFrame onRequestClose={() => !createBusy && setCreateKind(null)} size="bare" cardClassName="create-sheet" labelledBy="create-kanban-title">
            <div className="sheet-handle" aria-hidden="true" />
            <div className="flex items-center justify-between gap-3">
              <div><p className="eyebrow">{t.boardEyebrow}</p><h2 id="create-kanban-title" className="sheet-title">{createKind === 'task' ? t.newTaskTitle : t.newGoalTitle}</h2></div>
              <button type="button" className="icon-button" onClick={() => setCreateKind(null)} disabled={createBusy} aria-label={t.close} title={t.close}><XMarkIcon className="h-4 w-4" /></button>
            </div>
            <form className="mt-4 space-y-3" onSubmit={submitCreate}>
              <label className="settings-label" htmlFor="app-kanban-create-project">{t.projectLabel}</label>
              <select id="app-kanban-create-project" value={createProjectID} onChange={(event) => setCreateProjectID(event.target.value)} className="sheet-select" disabled={createBusy}>
                <option value="">{t.selectProjectPlaceholder}</option>
                {projects.map((project) => <option key={project.id} value={project.id}>{project.name}</option>)}
              </select>
              {createKind === 'task' ? (
                <>
                  <label className="settings-label" htmlFor="app-kanban-task-title">{t.taskTitleLabel}</label>
                  <input id="app-kanban-task-title" value={createTitle} onChange={(event) => setCreateTitle(event.target.value)} className="pairing-input" placeholder={t.taskTitlePlaceholder} disabled={createBusy} autoFocus />
                  <label className="settings-label" htmlFor="app-kanban-task-notes">{t.taskNotesLabel}</label>
                  <textarea id="app-kanban-task-notes" value={createNotes} onChange={(event) => setCreateNotes(event.target.value)} className="pairing-input min-h-24 resize-y" placeholder={t.optionalPlaceholder} disabled={createBusy} />
                </>
              ) : (
                <>
                  <label className="settings-label" htmlFor="app-kanban-goal-prompt">{t.goalDescriptionLabel}</label>
                  <textarea id="app-kanban-goal-prompt" value={createNotes} onChange={(event) => setCreateNotes(event.target.value)} className="pairing-input min-h-28 resize-y" placeholder={t.goalDescriptionPlaceholder} disabled={createBusy} autoFocus />
                  <p className="settings-note">{t.goalDefaultPolicyNote}</p>
                </>
              )}
              {createError && <p className="settings-error" role="alert">{createError}</p>}
              <button type="submit" className="primary-button primary-button--wide" disabled={createBusy || kanbanWritesBlocked || !createProjectID || (createKind === 'task' ? !createTitle.trim() : !createNotes.trim())} data-host-actionable="true">
                {createBusy ? t.submittingEllipsis : t.createAction}
              </button>
            </form>
          </SheetFrame>
      )}
    </>
  );
};
