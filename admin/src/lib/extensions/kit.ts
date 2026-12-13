import { api } from '$lib/api/client';
import { t } from '$lib/i18n/index.svelte';
import { router } from '$lib/router.svelte';
import { auth } from '$lib/stores/auth.svelte';
import DataTable from '$lib/components/dashboard/DataTable.svelte';
import Badge from '$lib/components/ui/Badge.svelte';
import Button from '$lib/components/ui/Button.svelte';
import Card from '$lib/components/ui/Card.svelte';
import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
import Drawer from '$lib/components/ui/Drawer.svelte';
import Input from '$lib/components/ui/Input.svelte';
import Modal from '$lib/components/ui/Modal.svelte';
import RelationField from '$lib/schema/RelationField.svelte';

export interface ExtensionUIKit {
  Badge: typeof Badge;
  Button: typeof Button;
  Card: typeof Card;
  ConfirmDialog: typeof ConfirmDialog;
  DataTable: typeof DataTable;
  Drawer: typeof Drawer;
  Input: typeof Input;
  Modal: typeof Modal;
  RecordPicker: typeof RelationField;
}

export interface ExtensionContext {
  api: typeof api;
  auth: typeof auth;
  router: typeof router;
  t: typeof t;
  ui: ExtensionUIKit;
}

export function createExtensionContext(): ExtensionContext {
  return {
    api,
    auth,
    router,
    t,
    ui: {
      Badge,
      Button,
      Card,
      ConfirmDialog,
      DataTable,
      Drawer,
      Input,
      Modal,
      RecordPicker: RelationField,
    },
  };
}
