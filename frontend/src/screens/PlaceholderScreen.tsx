// まだ作っていないタブ（さがす・ホット）の仮の画面。
import { PageHeader } from '../components/PageHeader'

export function PlaceholderScreen({ title, note }: { title: string; note: string }) {
  return (
    <main className="screen tabbed">
      <PageHeader title={title} />
      <section className="card stack">
        <p>この画面はこれから作ります。</p>
        <p className="muted">{note}</p>
      </section>
    </main>
  )
}
