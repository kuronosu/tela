// The apps of examples/, in the order of the pages of /examples/. The page fails
// to build when a folder of examples/ is not here.
export interface Example {
	id: string;
	name: string;
	blurb: string;
	/** Where the app runs; without it, the page shows a picture and `why`. */
	app?: string;
	why?: string;
	/** The commands that run it on a computer, with a clone of the repository. */
	run: string[];
	docs?: { label: string; href: string };
}

const here = (id: string) => ({ id, app: `/apps/${id}/`, run: [`go run ./examples/${id}`] });

export const groups: { label: string; items: Example[] }[] = [
	{
		label: 'In your browser',
		items: [
			{ ...here('kit'), app: '/kit/', name: 'Kit', blurb: 'Every component of package kit, in two styles and three languages.', docs: { label: 'Kit', href: '/docs/kit/' } },
			{ ...here('dashboard'), name: 'Dashboard', blurb: 'An analytics screen in panes of frosted glass.', docs: { label: 'Styling', href: '/docs/styling/' } },
			{ ...here('settings'), name: 'Settings', blurb: 'The preferences of a photo editor: one large form.', docs: { label: 'Forms', href: '/docs/forms-and-text-input/' } },
			{ ...here('login'), name: 'Login', blurb: 'Sign in or create an account, with a server that is pretend.', docs: { label: 'Forms', href: '/docs/forms-and-text-input/' } },
			{ ...here('chat'), name: 'Messages', blurb: 'Conversations, a long list of messages and replies.', docs: { label: 'Hooks', href: '/docs/hooks/' } },
			{ ...here('player'), name: 'Music player', blurb: 'A queue, a seek bar and the picture of a video.', docs: { label: 'Audio', href: '/docs/audio/' } },
			{ ...here('canvas'), name: 'Canvas', blurb: 'A chart, particles and a sketch pad, drawn by Go functions.', docs: { label: 'Canvas', href: '/docs/canvas/' } },
			{ ...here('texture'), run: ['cd examples/texture', 'go run .'], name: 'Texture', blurb: 'Animated scenes that the app renders itself.', docs: { label: 'Hooks', href: '/docs/hooks/' } },
			{ ...here('hello'), name: 'Hello', blurb: 'The smallest screen that looks like something.', docs: { label: 'Getting started', href: '/docs/getting-started/' } },
			{ ...here('counter'), name: 'Counter', blurb: 'One number and one button: the first app to read.', docs: { label: 'Getting started', href: '/docs/getting-started/' } },
		],
	},
	{
		label: 'With a server',
		items: [
			{ id: 'whiteboard', name: 'Whiteboard', blurb: 'People draw and write on one board at the same time.', why: 'It needs its server, which this site does not have.', run: ['go run ./cmd/tela run -web ./examples/whiteboard'], docs: { label: 'Web apps', href: '/docs/web-apps/' } },
			{ id: 'board', name: 'Task board', blurb: 'Shared tasks, with sign-in and what others do, live.', why: 'It needs its server, which this site does not have.', run: ['go run ./cmd/tela run -web ./examples/board'], docs: { label: 'Web apps', href: '/docs/web-apps/' } },
		],
	},
	{
		label: 'On the desktop',
		items: [
			{ id: 'notes', name: 'Notes', blurb: 'Markdown notes with a tray icon, a second window and sync.', why: 'It keeps its notes in SQLite, which does not run in a browser.', run: ['cd examples/notes', 'go run .'], docs: { label: 'Desktop', href: '/docs/desktop-integration/' } },
		],
	},
];

export const examples = groups.flatMap((g) => g.items);
