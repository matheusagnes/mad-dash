// jsdom suite (not node): the ui-store reads window.matchMedia at import time
// and persists through localStorage — both only exist in the jsdom project.
import { beforeEach, describe, expect, it } from 'vitest';
import {
  ASSISTANT_WIDTH_DEFAULT,
  ASSISTANT_WIDTH_MAX,
  ASSISTANT_WIDTH_MIN,
  clampAssistantWidth,
  useUiStore,
} from '@/app/ui-store';

function persisted(): Record<string, unknown> {
  const raw = window.localStorage.getItem('md.ui');
  return raw === null ? {} : (JSON.parse(raw).state as Record<string, unknown>);
}

beforeEach(() => {
  window.localStorage.clear();
  useUiStore.setState({ assistantOpen: false, assistantWidth: ASSISTANT_WIDTH_DEFAULT });
});

describe('ui-store — assistant dock', () => {
  it('starts closed', () => {
    expect(useUiStore.getState().assistantOpen).toBe(false);
  });

  it('toggles open and closed', () => {
    useUiStore.getState().toggleAssistant();
    expect(useUiStore.getState().assistantOpen).toBe(true);
    useUiStore.getState().toggleAssistant();
    expect(useUiStore.getState().assistantOpen).toBe(false);
  });

  it('sets the state explicitly', () => {
    useUiStore.getState().setAssistantOpen(true);
    expect(useUiStore.getState().assistantOpen).toBe(true);
  });

  it('persists assistantOpen alongside the other preferences', () => {
    useUiStore.getState().toggleAssistant();
    const state = persisted();
    expect(state.assistantOpen).toBe(true);
    // partialize must keep the pre-existing keys too.
    expect(state).toHaveProperty('theme');
    expect(state).toHaveProperty('locale');
    expect(state).toHaveProperty('sidebarCollapsed');
  });
});

describe('ui-store — assistant dock width', () => {
  it('starts at the default width', () => {
    expect(useUiStore.getState().assistantWidth).toBe(ASSISTANT_WIDTH_DEFAULT);
    expect(ASSISTANT_WIDTH_DEFAULT).toBe(320);
  });

  it('clamps a width to the usable range', () => {
    expect(clampAssistantWidth(10)).toBe(ASSISTANT_WIDTH_MIN);
    expect(clampAssistantWidth(9999)).toBe(ASSISTANT_WIDTH_MAX);
    expect(clampAssistantWidth(401.4)).toBe(401);
    // A corrupted persisted value must not turn the dock into NaN px.
    expect(clampAssistantWidth(Number.NaN)).toBe(ASSISTANT_WIDTH_DEFAULT);
  });

  it('clamps through the setter too', () => {
    useUiStore.getState().setAssistantWidth(1000);
    expect(useUiStore.getState().assistantWidth).toBe(ASSISTANT_WIDTH_MAX);
    useUiStore.getState().setAssistantWidth(100);
    expect(useUiStore.getState().assistantWidth).toBe(ASSISTANT_WIDTH_MIN);
    useUiStore.getState().setAssistantWidth(420);
    expect(useUiStore.getState().assistantWidth).toBe(420);
  });

  it('resets to the default (the double-click escape hatch)', () => {
    useUiStore.getState().setAssistantWidth(600);
    useUiStore.getState().resetAssistantWidth();
    expect(useUiStore.getState().assistantWidth).toBe(ASSISTANT_WIDTH_DEFAULT);
  });

  it('persists the width alongside the other preferences', () => {
    useUiStore.getState().setAssistantWidth(480);
    const state = persisted();
    expect(state.assistantWidth).toBe(480);
    expect(state).toHaveProperty('assistantOpen');
    expect(state).toHaveProperty('theme');
  });
});
