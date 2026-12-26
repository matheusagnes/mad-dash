import { Sparkles } from 'lucide-react';
import { cn } from '@/lib/cn';
import { apiUrl } from '@/lib/http';
import { brandFile, type AssistantFace } from '@/shared/look';

/** The picture that the organization chose, or the one of the product. */
export function AssistantIcon({ face, className }: { face?: AssistantFace; className?: string }) {
  const source = brandFile(face?.icon, apiUrl(''));
  return source ? (
    <img src={source} alt="" className={cn('shrink-0 rounded object-contain', className)} />
  ) : (
    <Sparkles aria-hidden className={cn('shrink-0 text-primary', className)} />
  );
}
