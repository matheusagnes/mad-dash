import { useState } from 'react';
import { Navigate, Outlet } from 'react-router';
import { cameBack, cameWithLink } from './login';

/** Sends who left from a link back to it, with what the service gave. Members go on. */
export function WithLinkOrMember() {
  const [back] = useState(() => {
    const link = cameWithLink();
    return link === null ? null : { link, sent: cameBack(window.location.search) };
  });
  if (back === null) return <Outlet />;
  return <Navigate to={`/connect-account/${back.link}`} replace state={back.sent} />;
}
