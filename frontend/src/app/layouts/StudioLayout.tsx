import { Outlet } from 'react-router';
import { Sidebar, SidebarDrawer } from '@/app/layouts/Sidebar';
import { Topbar } from '@/app/layouts/Topbar';
import { AssistantDock } from '@/features/assistant/components/AssistantDock';
import { FirstRunGate } from '@/features/onboarding/components/FirstRunGate';
import { ShortcutLayer } from '@/features/shortcuts/components/ShortcutLayer';

export function StudioLayout() {
  return (
    <div className="flex h-screen overflow-hidden bg-background">
      {/* Keyboard layer + `?` cheat sheet: mounted once, for every studio
          screen. Renders no chrome of its own. */}
      <ShortcutLayer />
      {/* Sends a brand-new member to /primeiros-passos exactly once. */}
      <FirstRunGate />
      {/* Two shapes of the same navigation: a rail from `lg` up, an overlay
          drawer below it (only one is ever visible). */}
      <Sidebar />
      <SidebarDrawer />
      <div className="flex min-w-0 flex-1 flex-col">
        <Topbar />
        <main className="flex-1 overflow-y-auto p-4 sm:p-6">
          <Outlet />
        </main>
      </div>
      {/* Right rail, mounted OUTSIDE the main column so it keeps its own
          full-height scroll and survives route changes with the chat intact.
          Below `lg` it takes over the whole viewport instead — see the dock. */}
      <AssistantDock />
    </div>
  );
}
