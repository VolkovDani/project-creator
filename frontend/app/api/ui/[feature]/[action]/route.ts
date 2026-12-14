import 'server-only';
import { handleUI } from '../../../../../lib/handler';

export async function POST(
  request: Request,
  { params }: { params: Promise<{ feature: string; action: string }> },
) {
  const { feature, action } = await params;
  return handleUI(request, feature + '/' + action);
}
